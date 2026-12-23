// Package search implements a small, dependency-free hybrid lexical index over
// the documents visible to companion. It is intentionally in-memory: the active
// changeset overlay is cheap to materialize, and no SQLite cache is needed yet.
//
// Ranking combines document-level metadata signals (title, topics, owners,
// related IDs, languages, reference paths/symbols) with section-level BM25
// chunks split by Markdown heading. Query and index tokens are normalized with
// camelCase/path splitting, light stemming and plural handling; unknown query
// terms may fall back to a bounded trigram similarity match. Results include a
// best-section snippet, file-relative line number, matched terms and a
// human-readable why string.
package search

import (
	"errors"
	"math"
	"sort"
	"strings"
	"unicode"

	"github.com/repocompanion/companion/internal/store"
)

const (
	bm25K1 = 1.2
	bm25B  = 0.75

	headingWeight = 3.0
	bodyWeight    = 1.0

	// Document score aggregates the best section chunks so a single matching
	// section is not diluted by a long unrelated body.
	secondChunkWeight = 0.4
	thirdChunkWeight  = 0.15

	// Related documents receive a fraction of a strong neighbor's score when
	// they are already lexically relevant (a reranking/backlink signal).
	relatedBoostFactor = 0.15

	fuzzyMinLen        = 5
	fuzzyMaxLenDiff    = 2
	fuzzyMinSimilarity = 0.62
	fuzzyWeightFactor  = 0.75
)

type Result struct {
	Path         string   `json:"path"`
	ID           string   `json:"id,omitempty"`
	Title        string   `json:"title,omitempty"`
	Kind         string   `json:"kind,omitempty"`
	Status       string   `json:"status,omitempty"`
	Score        float64  `json:"score"`
	Snippet      string   `json:"snippet,omitempty"`
	Line         int      `json:"line,omitempty"`
	Section      string   `json:"section,omitempty"`
	MatchedTerms []string `json:"matched_terms,omitempty"`
	Why          string   `json:"why,omitempty"`
	Source       string   `json:"source,omitempty"`
	State        string   `json:"state,omitempty"`
}

type fieldDoc struct {
	counts map[string]int
}

type docMeta struct {
	doc        *store.Doc
	fields     map[string]fieldDoc
	length     int
	chunkStart int
	chunkCount int
	neighbors  []int
}

type sectionLine struct {
	index int // 0-based line index within the Markdown body
	text  string
}

type chunk struct {
	heading       string
	headingLine   int // 0-based body line index; -1 for the intro section
	lines         []sectionLine
	headingCounts map[string]int
	bodyCounts    map[string]int
	length        int
}

type Index struct {
	docs        []docMeta
	chunks      []chunk
	docDF       map[string]int
	chunkDF     map[string]int
	avgDocLen   float64
	avgChunkLen float64

	rawVocab        map[string]string // normalized raw token -> stem
	fuzzyTerms      []string          // sorted raw tokens eligible for typo fallback
	trigramPostings map[string][]int  // trigram -> indexes into fuzzyTerms
}

type rawToken struct {
	raw  string
	stem string
}

type resolvedTerm struct {
	raw      string
	stem     string
	fuzzyRaw string
	weight   float64
	idfDoc   float64
	idfChunk float64
}

type docScore struct {
	fields    map[string]bool
	matched   []string
	fuzzy     []string
	baseScore float64
	bestChunk int // index into Index.chunks, -1 if no section matched
}

var metaFieldOrder = []string{"title", "topics", "owners", "refs", "related", "languages"}

var fieldWeights = map[string]float64{
	"title":     6,
	"topics":    5,
	"owners":    2,
	"refs":      1.5,
	"related":   2,
	"languages": 2,
}

var stopwords = map[string]bool{
	"a": true, "an": true, "and": true, "are": true, "as": true, "at": true,
	"be": true, "by": true, "do": true, "does": true, "for": true, "from": true,
	"how": true, "in": true, "is": true, "it": true, "of": true, "on": true,
	"or": true, "our": true, "that": true, "the": true, "this": true, "to": true,
	"we": true, "what": true, "when": true, "where": true, "with": true,
	"implement": true, "implementing": true, "add": true, "new": true,
	"use": true, "using": true, "write": true, "create": true,
}

// New builds an index over the supplied documents.
func New(docs []*store.Doc) *Index {
	idx := &Index{
		docDF:           map[string]int{},
		chunkDF:         map[string]int{},
		rawVocab:        map[string]string{},
		trigramPostings: map[string][]int{},
	}
	var totalDocLen, totalChunkLen int
	for _, d := range docs {
		if d == nil {
			continue
		}
		meta := docMeta{doc: d, fields: map[string]fieldDoc{}, chunkStart: len(idx.chunks)}
		seenDocTerms := map[string]bool{}
		for _, name := range metaFieldOrder {
			counts := idx.collectTokens(fieldText(d, name))
			meta.fields[name] = fieldDoc{counts: counts}
			for term, count := range counts {
				meta.length += count
				if !seenDocTerms[term] {
					idx.docDF[term]++
					seenDocTerms[term] = true
				}
			}
		}
		for _, sec := range splitSections(d.Body) {
			headingCounts := idx.collectTokens(sec.heading)
			var bodyText strings.Builder
			for _, ln := range sec.lines {
				if bodyText.Len() > 0 {
					bodyText.WriteByte('\n')
				}
				bodyText.WriteString(ln.text)
			}
			bodyCounts := idx.collectTokens(bodyText.String())
			length := sumCounts(headingCounts) + sumCounts(bodyCounts)
			if length == 0 {
				continue
			}
			idx.chunks = append(idx.chunks, chunk{
				heading:       sec.heading,
				headingLine:   sec.headingLine,
				lines:         sec.lines,
				headingCounts: headingCounts,
				bodyCounts:    bodyCounts,
				length:        length,
			})
			seenChunkTerms := map[string]bool{}
			for term := range headingCounts {
				if !seenChunkTerms[term] {
					idx.chunkDF[term]++
					seenChunkTerms[term] = true
				}
			}
			for term := range bodyCounts {
				if !seenChunkTerms[term] {
					idx.chunkDF[term]++
					seenChunkTerms[term] = true
				}
			}
			for term := range seenChunkTerms {
				if !seenDocTerms[term] {
					idx.docDF[term]++
					seenDocTerms[term] = true
				}
			}
			totalChunkLen += length
		}
		meta.chunkCount = len(idx.chunks) - meta.chunkStart
		totalDocLen += meta.length
		idx.docs = append(idx.docs, meta)
	}
	if len(idx.docs) > 0 {
		idx.avgDocLen = float64(totalDocLen) / float64(len(idx.docs))
	}
	if len(idx.chunks) > 0 {
		idx.avgChunkLen = float64(totalChunkLen) / float64(len(idx.chunks))
	}
	idx.buildFuzzyVocab()
	idx.buildRelated()
	return idx
}

func (idx *Index) collectTokens(text string) map[string]int {
	counts := map[string]int{}
	for _, tok := range rawTokens(text) {
		counts[tok.stem]++
		idx.rawVocab[tok.raw] = tok.stem
	}
	return counts
}

func sumCounts(counts map[string]int) int {
	total := 0
	for _, n := range counts {
		total += n
	}
	return total
}

func (idx *Index) buildFuzzyVocab() {
	for raw := range idx.rawVocab {
		if runeLen(raw) >= fuzzyMinLen {
			idx.fuzzyTerms = append(idx.fuzzyTerms, raw)
		}
	}
	sort.Strings(idx.fuzzyTerms)
	for i, term := range idx.fuzzyTerms {
		for tri := range trigramSet(term) {
			idx.trigramPostings[tri] = append(idx.trigramPostings[tri], i)
		}
	}
}

func (idx *Index) buildRelated() {
	byID := map[string][]int{}
	byPath := map[string]int{}
	for i := range idx.docs {
		d := idx.docs[i].doc
		if d.Frontmatter.ID != "" {
			byID[d.Frontmatter.ID] = append(byID[d.Frontmatter.ID], i)
		}
		byPath[d.Path] = i
	}
	sets := make([]map[int]bool, len(idx.docs))
	addEdge := func(a, b int) {
		if a == b {
			return
		}
		if sets[a] == nil {
			sets[a] = map[int]bool{}
		}
		if sets[b] == nil {
			sets[b] = map[int]bool{}
		}
		sets[a][b] = true
		sets[b][a] = true
	}
	for i := range idx.docs {
		for _, rel := range idx.docs[i].doc.Frontmatter.Related {
			rel = strings.TrimSpace(rel)
			if rel == "" {
				continue
			}
			targets := byID[rel]
			if len(targets) == 0 {
				if j, ok := byPath[rel]; ok {
					targets = []int{j}
				}
			}
			for _, j := range targets {
				addEdge(i, j)
			}
		}
	}
	for i := range sets {
		if len(sets[i]) == 0 {
			continue
		}
		neighbors := make([]int, 0, len(sets[i]))
		for j := range sets[i] {
			neighbors = append(neighbors, j)
		}
		sort.Slice(neighbors, func(a, b int) bool {
			return idx.docs[neighbors[a]].doc.Path < idx.docs[neighbors[b]].doc.Path
		})
		idx.docs[i].neighbors = neighbors
	}
}

// Search ranks docs for query and returns at most limit results.
func (idx *Index) Search(query string, limit int) ([]Result, error) {
	raw := rawTokens(query)
	if len(raw) == 0 {
		return nil, errors.New("search query is required")
	}
	terms := idx.resolveTerms(raw)
	if len(terms) == 0 {
		return nil, nil
	}
	if limit <= 0 {
		limit = 50
	}
	lowerQuery := strings.ToLower(strings.TrimSpace(query))

	// Build field-set lookup for snippets once per query.
	termSet := map[string]bool{}
	for _, t := range terms {
		termSet[t.stem] = true
	}

	scores := make([]docScore, len(idx.docs))
	baseScores := make([]float64, len(idx.docs))
	for di := range idx.docs {
		dm := &idx.docs[di]
		ds := docScore{fields: map[string]bool{}, bestChunk: -1}
		chunkScores := make([]float64, dm.chunkCount)
		for _, t := range terms {
			matched := false
			weightedTF := 0.0
			for _, name := range metaFieldOrder {
				f := dm.fields[name]
				if tf := f.counts[t.stem]; tf > 0 {
					weightedTF += float64(tf) * fieldWeights[name]
					ds.fields[name] = true
				}
			}
			if weightedTF > 0 {
				lengthNorm := 1.0
				if idx.avgDocLen > 0 {
					lengthNorm = 1 - bm25B + bm25B*float64(dm.length)/idx.avgDocLen
				}
				score := t.idfDoc * (weightedTF * (bm25K1 + 1)) / (weightedTF + bm25K1*lengthNorm)
				ds.baseScore += score * t.weight
				matched = true
			}
			for k := 0; k < dm.chunkCount; k++ {
				ch := &idx.chunks[dm.chunkStart+k]
				ht := ch.headingCounts[t.stem]
				bt := ch.bodyCounts[t.stem]
				if ht == 0 && bt == 0 {
					continue
				}
				if ht > 0 {
					ds.fields["headings"] = true
				}
				if bt > 0 {
					ds.fields["body"] = true
				}
				weighted := float64(ht)*headingWeight + float64(bt)*bodyWeight
				lengthNorm := 1.0
				if idx.avgChunkLen > 0 {
					lengthNorm = 1 - bm25B + bm25B*float64(ch.length)/idx.avgChunkLen
				}
				score := t.idfChunk * (weighted * (bm25K1 + 1)) / (weighted + bm25K1*lengthNorm)
				chunkScores[k] += score * t.weight
				matched = true
			}
			if matched {
				ds.matched = append(ds.matched, t.raw)
				if t.fuzzyRaw != "" {
					ds.fuzzy = append(ds.fuzzy, t.raw+"~"+t.fuzzyRaw)
				}
			}
		}

		var top1, top2, top3 float64
		bestK := -1
		for k, sc := range chunkScores {
			if sc > top1 {
				top3, top2, top1 = top2, top1, sc
				bestK = k
			} else if sc > top2 {
				top3, top2 = top2, sc
			} else if sc > top3 {
				top3 = sc
			}
		}
		direct := ds.baseScore + top1 + secondChunkWeight*top2 + thirdChunkWeight*top3
		if direct > 0 {
			if lowerQuery != "" && strings.Contains(strings.ToLower(dm.doc.Frontmatter.Title), lowerQuery) {
				direct += 6
			}
			if lowerQuery != "" && strings.Contains(strings.ToLower(dm.doc.Body), lowerQuery) {
				direct += 1.5
			}
			baseScores[di] = direct
			if bestK >= 0 {
				ds.bestChunk = dm.chunkStart + bestK
			}
		} else {
			ds.matched = nil
			ds.fuzzy = nil
		}
		scores[di] = ds
	}

	relatedBoost := make([]float64, len(idx.docs))
	relatedSource := make([]int, len(idx.docs))
	for i := range relatedSource {
		relatedSource[i] = -1
	}
	for i := range idx.docs {
		if baseScores[i] <= 0 {
			continue
		}
		boost := baseScores[i] * relatedBoostFactor
		for _, j := range idx.docs[i].neighbors {
			if baseScores[j] <= 0 {
				continue
			}
			if boost > relatedBoost[j] ||
				(boost == relatedBoost[j] && relatedSource[j] >= 0 &&
					idx.docs[i].doc.Path < idx.docs[relatedSource[j]].doc.Path) {
				relatedBoost[j] = boost
				relatedSource[j] = i
			}
		}
	}

	var results []Result
	for i := range idx.docs {
		total := baseScores[i] + relatedBoost[i]
		if total <= 0 {
			continue
		}
		doc := idx.docs[i].doc
		switch doc.Frontmatter.Status {
		case "approved":
			total *= 1.05
		case "deprecated", "superseded":
			total *= 0.35
		}
		ds := &scores[i]
		section := ""
		snippet := strings.TrimSpace(doc.Frontmatter.Title)
		line := 0
		if ds.bestChunk >= 0 {
			ch := &idx.chunks[ds.bestChunk]
			section = ch.heading
			snippet, line = chunkSnippet(doc, ch, termSet)
		}
		fields := sortedFields(ds.fields)
		why := "matched"
		if len(fields) > 0 {
			why += " in " + strings.Join(fields, ", ")
		}
		if section != "" {
			why += "; section: " + section
		}
		if len(ds.fuzzy) > 0 {
			why += "; fuzzy: " + strings.Join(ds.fuzzy, ", ")
		}
		if relatedSource[i] >= 0 {
			label := relatedLabel(idx.docs[relatedSource[i]].doc)
			if len(fields) == 0 && len(ds.matched) == 0 {
				why = "matched via related: " + label
			} else {
				why += "; related: " + label
			}
		}
		results = append(results, Result{
			Path:         doc.Path,
			ID:           doc.Frontmatter.ID,
			Title:        doc.Frontmatter.Title,
			Kind:         doc.Frontmatter.Kind,
			Status:       doc.Frontmatter.Status,
			Score:        math.Round(total*100) / 100,
			Snippet:      snippet,
			Line:         line,
			Section:      section,
			MatchedTerms: append([]string(nil), ds.matched...),
			Why:          why,
		})
	}
	sort.SliceStable(results, func(i, j int) bool {
		if results[i].Score != results[j].Score {
			return results[i].Score > results[j].Score
		}
		return results[i].Path < results[j].Path
	})
	if len(results) > limit {
		results = results[:limit]
	}
	return results, nil
}

func (idx *Index) resolveTerms(raw []rawToken) []resolvedTerm {
	var terms []resolvedTerm
	seen := map[string]bool{}
	for _, tok := range raw {
		stem := tok.stem
		fuzzyRaw := ""
		weight := 1.0
		if idx.docDF[stem] == 0 {
			variant, sim, ok := idx.fuzzyMatch(tok.raw)
			if !ok {
				continue
			}
			stem = idx.rawVocab[variant]
			if stem == "" || idx.docDF[stem] == 0 {
				continue
			}
			fuzzyRaw = variant
			weight = fuzzyWeightFactor * sim
		}
		if seen[stem] {
			continue
		}
		seen[stem] = true
		terms = append(terms, resolvedTerm{
			raw:      tok.raw,
			stem:     stem,
			fuzzyRaw: fuzzyRaw,
			weight:   weight,
			idfDoc:   bm25IDF(len(idx.docs), idx.docDF[stem]),
			idfChunk: bm25IDF(len(idx.chunks), idx.chunkDF[stem]),
		})
	}
	return terms
}

func bm25IDF(n, df int) float64 {
	if n == 0 || df == 0 {
		return 0
	}
	return math.Log(1 + (float64(n-df)+0.5)/(float64(df)+0.5))
}

func (idx *Index) fuzzyMatch(raw string) (string, float64, bool) {
	if runeLen(raw) < fuzzyMinLen || len(idx.fuzzyTerms) == 0 {
		return "", 0, false
	}
	qset := trigramSet(raw)
	if len(qset) == 0 {
		return "", 0, false
	}
	candidates := map[int]bool{}
	for tri := range qset {
		for _, i := range idx.trigramPostings[tri] {
			candidates[i] = true
		}
	}
	if len(candidates) == 0 {
		return "", 0, false
	}
	idxList := make([]int, 0, len(candidates))
	for i := range candidates {
		idxList = append(idxList, i)
	}
	sort.Ints(idxList)
	rawLen := runeLen(raw)
	bestTerm := ""
	bestSim := 0.0
	for _, i := range idxList {
		term := idx.fuzzyTerms[i]
		if absInt(runeLen(term)-rawLen) > fuzzyMaxLenDiff {
			continue
		}
		sim := diceSimilarity(qset, trigramSet(term))
		if sim < fuzzyMinSimilarity {
			continue
		}
		if sim > bestSim || (sim == bestSim && (bestTerm == "" || term < bestTerm)) {
			bestSim = sim
			bestTerm = term
		}
	}
	if bestTerm == "" {
		return "", 0, false
	}
	return bestTerm, bestSim, true
}

func trigramSet(s string) map[string]bool {
	r := []rune(s)
	set := map[string]bool{}
	for i := 0; i+3 <= len(r); i++ {
		set[string(r[i:i+3])] = true
	}
	return set
}

func diceSimilarity(a, b map[string]bool) float64 {
	if len(a) == 0 || len(b) == 0 {
		return 0
	}
	small, large := a, b
	if len(small) > len(large) {
		small, large = large, small
	}
	inter := 0
	for k := range small {
		if large[k] {
			inter++
		}
	}
	return 2 * float64(inter) / float64(len(a)+len(b))
}

func absInt(n int) int {
	if n < 0 {
		return -n
	}
	return n
}

func runeLen(s string) int { return len([]rune(s)) }

func relatedLabel(d *store.Doc) string {
	if d.Frontmatter.ID != "" {
		return d.Frontmatter.ID
	}
	return d.Path
}

// Search is a convenience for one-shot queries over a document set.
func Search(docs []*store.Doc, query string, limit int) ([]Result, error) {
	return New(docs).Search(query, limit)
}

func fieldText(d *store.Doc, field string) string {
	f := d.Frontmatter
	switch field {
	case "title":
		return f.Title + " " + f.ID + " " + d.Path
	case "topics":
		return strings.Join(f.Topics, " ")
	case "owners":
		return strings.Join(f.Owners, " ")
	case "related":
		return strings.Join(f.Related, " ")
	case "languages":
		return strings.Join(f.Languages, " ")
	case "references", "refs":
		var b strings.Builder
		for _, r := range f.ReferenceImpls {
			b.WriteString(r.Repo)
			b.WriteByte(' ')
			b.WriteString(r.Path)
			b.WriteByte(' ')
			b.WriteString(r.Symbol)
			b.WriteByte(' ')
			b.WriteString(r.Kind)
			b.WriteByte(' ')
			b.WriteString(r.Ref)
			b.WriteByte(' ')
			b.WriteString(r.Commit)
			b.WriteByte(' ')
		}
		return b.String()
	default:
		return ""
	}
}

type section struct {
	heading     string
	headingLine int
	lines       []sectionLine
}

func splitSections(body string) []section {
	lines := strings.Split(body, "\n")
	var sections []section
	cur := section{headingLine: -1}
	fence := ""
	flush := func() {
		if cur.heading != "" || len(cur.lines) > 0 {
			sections = append(sections, cur)
		}
	}
	for i, raw := range lines {
		trimmed := strings.TrimSpace(raw)
		if fence != "" {
			cur.lines = append(cur.lines, sectionLine{index: i, text: raw})
			if strings.HasPrefix(trimmed, fence) {
				fence = ""
			}
			continue
		}
		if strings.HasPrefix(trimmed, "```") || strings.HasPrefix(trimmed, "~~~") {
			fence = trimmed[:3]
			cur.lines = append(cur.lines, sectionLine{index: i, text: raw})
			continue
		}
		if _, text, ok := parseHeading(trimmed); ok {
			flush()
			cur = section{heading: text, headingLine: i}
			continue
		}
		cur.lines = append(cur.lines, sectionLine{index: i, text: raw})
	}
	flush()
	return sections
}

func parseHeading(trimmed string) (int, string, bool) {
	if !strings.HasPrefix(trimmed, "#") {
		return 0, "", false
	}
	n := 0
	for n < len(trimmed) && trimmed[n] == '#' {
		n++
	}
	if n > 6 {
		return 0, "", false
	}
	rest := trimmed[n:]
	if rest != "" && rest[0] != ' ' && rest[0] != '\t' {
		return 0, "", false
	}
	text := strings.TrimSpace(strings.TrimRight(strings.TrimSpace(rest), "#"))
	if text == "" {
		return 0, "", false
	}
	return n, text, true
}

// Tokenize lowercases and splits text into unique, searchable stems. Queries
// use this form so a repeated word does not weight the query more heavily.
func Tokenize(s string) []string {
	tokens := tokenizeAll(s)
	seen := make(map[string]bool, len(tokens))
	out := make([]string, 0, len(tokens))
	for _, token := range tokens {
		if seen[token] {
			continue
		}
		seen[token] = true
		out = append(out, token)
	}
	return out
}

// tokenizeAll is the indexing form: it keeps every occurrence so term
// frequency and document length are measured correctly by BM25.
func tokenizeAll(s string) []string {
	raw := rawTokens(s)
	out := make([]string, 0, len(raw))
	for _, tok := range raw {
		out = append(out, tok.stem)
	}
	return out
}

func rawTokens(s string) []rawToken {
	var out []rawToken
	for _, word := range splitWords(s) {
		if runeLen(word) < 2 || stopwords[word] {
			continue
		}
		out = append(out, rawToken{raw: word, stem: stem(word)})
	}
	return out
}

func splitWords(s string) []string {
	var words []string
	for _, chunk := range strings.FieldsFunc(s, func(r rune) bool {
		return !unicode.IsLetter(r) && !unicode.IsDigit(r)
	}) {
		words = append(words, splitCamel(chunk)...)
	}
	return words
}

func splitCamel(word string) []string {
	runes := []rune(word)
	if len(runes) == 0 {
		return nil
	}
	var parts []string
	start := 0
	emit := func(end int) {
		if end > start {
			parts = append(parts, strings.ToLower(string(runes[start:end])))
		}
	}
	for i := 1; i < len(runes); i++ {
		prev, cur := runes[i-1], runes[i]
		var next rune
		if i+1 < len(runes) {
			next = runes[i+1]
		}
		if unicode.IsUpper(cur) {
			if unicode.IsLower(prev) || unicode.IsDigit(prev) ||
				(unicode.IsUpper(prev) && next != 0 && unicode.IsLower(next)) {
				emit(i)
				start = i
			}
		}
	}
	emit(len(runes))
	if len(parts) == 0 {
		return []string{strings.ToLower(word)}
	}
	return parts
}

// stem applies light, deterministic suffix normalization. It is intentionally
// conservative: enough to connect plural and verb forms used in natural task
// queries without a language-specific dictionary.
func stem(word string) string {
	w := strings.ToLower(word)
	if len(w) <= 3 {
		return w
	}
	if strings.HasSuffix(w, "ies") && len(w) > 4 {
		w = w[:len(w)-3] + "y"
	} else if strings.HasSuffix(w, "es") && len(w) > 4 && hardSibilant(w[:len(w)-2]) {
		w = w[:len(w)-2]
	} else if strings.HasSuffix(w, "s") && len(w) > 3 &&
		!strings.HasSuffix(w, "ss") && !strings.HasSuffix(w, "us") && !strings.HasSuffix(w, "is") {
		w = w[:len(w)-1]
	}
	if strings.HasSuffix(w, "ied") && len(w) > 4 {
		w = w[:len(w)-3] + "y"
	} else if strings.HasSuffix(w, "ed") && len(w) > 4 {
		w = reduceDouble(w[:len(w)-2])
	} else if strings.HasSuffix(w, "ing") && len(w) > 5 {
		w = reduceDouble(w[:len(w)-3])
	}
	if strings.HasSuffix(w, "ment") && len(w) > 7 {
		w = w[:len(w)-4]
	}
	if strings.HasSuffix(w, "er") && len(w) > 5 {
		w = reduceDouble(w[:len(w)-2])
	}
	if strings.HasSuffix(w, "ency") && len(w) > 6 {
		w = w[:len(w)-4]
	} else if strings.HasSuffix(w, "ence") && len(w) > 6 {
		w = w[:len(w)-4]
	} else if strings.HasSuffix(w, "ent") && len(w) > 6 {
		w = w[:len(w)-3]
	}
	if strings.HasSuffix(w, "e") && len(w) > 3 {
		w = w[:len(w)-1]
	}
	if len(w) < 2 {
		return word
	}
	return w
}

func hardSibilant(s string) bool {
	return strings.HasSuffix(s, "s") || strings.HasSuffix(s, "x") ||
		strings.HasSuffix(s, "z") || strings.HasSuffix(s, "ch") ||
		strings.HasSuffix(s, "sh")
}

func reduceDouble(s string) string {
	if len(s) < 4 {
		return s
	}
	last := s[len(s)-1]
	if last == s[len(s)-2] && last != 'l' && last != 's' && last != 'z' {
		return s[:len(s)-1]
	}
	return s
}

func chunkSnippet(d *store.Doc, ch *chunk, terms map[string]bool) (string, int) {
	bestText, bestLine, bestHits := "", 0, 0
	consider := func(lineIndex int, text string) {
		trimmed := strings.TrimSpace(text)
		if trimmed == "" {
			return
		}
		seen := map[string]bool{}
		hits := 0
		for _, tok := range rawTokens(trimmed) {
			if terms[tok.stem] && !seen[tok.stem] {
				seen[tok.stem] = true
				hits++
			}
		}
		if hits > bestHits {
			bestHits = hits
			bestText = trimmed
			bestLine = lineIndex
		}
	}
	if ch.heading != "" && ch.headingLine >= 0 {
		consider(ch.headingLine, ch.heading)
	}
	for _, ln := range ch.lines {
		consider(ln.index, ln.text)
	}
	if bestHits == 0 {
		return strings.TrimSpace(d.Frontmatter.Title), 0
	}
	if runes := []rune(bestText); len(runes) > 240 {
		bestText = string(runes[:237]) + "..."
	}
	return bestText, d.BodyLine + bestLine + 1
}

func sortedFields(set map[string]bool) []string {
	out := make([]string, 0, len(set))
	for f := range set {
		out = append(out, f)
	}
	sort.Strings(out)
	return out
}
