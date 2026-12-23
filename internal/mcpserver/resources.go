package mcpserver

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"strings"
	"time"

	"github.com/modelcontextprotocol/go-sdk/jsonrpc"
	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/repocompanion/companion/internal/changeset"
	"github.com/repocompanion/companion/internal/templates"
)

const (
	docResourcePrefix      = "companion://docs/"
	templateResourcePrefix = "companion://templates/"
)

func invalidResourceParams(err error) error {
	return &jsonrpc.Error{Code: jsonrpc.CodeInvalidParams, Message: err.Error()}
}

func resourceNotFound(uri, detail string) error {
	if detail == "" {
		return mcp.ResourceNotFoundError(uri)
	}
	return fmt.Errorf("%w: %s", mcp.ResourceNotFoundError(uri), detail)
}

func registerResources(s *mcp.Server, p *provider) {
	s.AddResourceTemplate(&mcp.ResourceTemplate{
		URITemplate: "companion://docs/{+path}",
		Name:        "companion-docs",
		Title:       "companion documents",
		Description: "Read a document from the companion store; path is project-relative or store-relative.",
		MIMEType:    "text/markdown",
	}, func(ctx context.Context, req *mcp.ReadResourceRequest) (*mcp.ReadResourceResult, error) {
		uri := req.Params.URI
		if !strings.HasPrefix(uri, docResourcePrefix) {
			return nil, invalidResourceParams(fmt.Errorf("unsupported document resource %q", uri))
		}
		raw := strings.TrimPrefix(uri, docResourcePrefix)
		relPath, err := url.PathUnescape(raw)
		if err != nil {
			return nil, invalidResourceParams(fmt.Errorf("invalid document resource path: %w", err))
		}
		sess, err := p.sessionFor(ctx, req.Session, "")
		if err != nil {
			return nil, err
		}
		if err := requireStore(sess); err != nil {
			return nil, err
		}
		rel, err := resolvePath(sess, relPath)
		if err != nil {
			return nil, invalidResourceParams(err)
		}
		area, err := changeset.AreaForPath(rel)
		if err != nil {
			return nil, invalidResourceParams(err)
		}
		content, source, state, err := sess.Manager.ReadFileState(ctx, area, rel)
		if err != nil {
			if errors.Is(err, changeset.ErrNotFound) {
				return nil, resourceNotFound(uri, "")
			}
			return nil, err
		}
		if state == changeset.DocStateDeleted {
			return nil, resourceNotFound(uri, fmt.Sprintf("%s is deleted in %s", rel, source))
		}
		return &mcp.ReadResourceResult{Contents: []*mcp.ResourceContents{{
			URI: uri, MIMEType: "text/markdown", Text: content,
		}}}, nil
	})

	s.AddResourceTemplate(&mcp.ResourceTemplate{
		URITemplate: "companion://templates/{kind}",
		Name:        "companion-templates",
		Title:       "companion templates",
		Description: "Read a canonical document skeleton: adr, pattern, flow, runbook, standard, readme or architecture.",
		MIMEType:    "text/markdown",
	}, func(ctx context.Context, req *mcp.ReadResourceRequest) (*mcp.ReadResourceResult, error) {
		uri := req.Params.URI
		if !strings.HasPrefix(uri, templateResourcePrefix) {
			return nil, invalidResourceParams(fmt.Errorf("unsupported template resource %q", uri))
		}
		kind := strings.TrimPrefix(uri, templateResourcePrefix)
		content, err := templates.Render(kind, templates.Data{
			Title: "Document title", ID: "document-id",
			Date: time.Now().Format("2006-01-02"), Status: "proposed", Owner: "team",
		})
		if err != nil {
			return nil, invalidResourceParams(err)
		}
		return &mcp.ReadResourceResult{Contents: []*mcp.ResourceContents{{
			URI: uri, MIMEType: "text/markdown", Text: content,
		}}}, nil
	})
}
