package apps

import (
	"embed"
	"fmt"
	"io/fs"
	"path"
)

const (
	// MIMEType is the required MIME type for MCP Apps HTML resources.
	MIMEType = "text/html;profile=mcp-app"

	// ExtensionName is the MCP Apps extension identifier.
	ExtensionName = "io.modelcontextprotocol/ui"
)

// AppResource describes a single-file MCP App HTML resource embedded in the binary.
type AppResource struct {
	URI           string
	Name          string
	Title         string
	Description   string
	File          string
	PrefersBorder bool
}

//go:embed all:dist
var distFS embed.FS

// Registry returns the MCP App UI resources served by Homebox.
func Registry() []AppResource {
	return []AppResource{
		{
			URI:           "ui://homebox/spend-dashboard.html",
			Name:          "homebox-spend-dashboard",
			Title:         "Homebox Spend & Valuation Dashboard",
			Description:   "Interactive spend summary dashboard with SVG charts, date filtering, and click-to-drill-down.",
			File:          "spend-dashboard.html",
			PrefersBorder: true,
		},
		{
			URI:           "ui://homebox/inventory-explorer.html",
			Name:          "homebox-inventory-explorer",
			Title:         "Homebox Inventory Explorer",
			Description:   "Interactive searchable inventory table and card grid with lazy thumbnails and quick actions.",
			File:          "inventory-explorer.html",
			PrefersBorder: true,
		},
	}
}

// HasBundle reports whether the given filename is embedded under dist/.
func HasBundle(file string) bool {
	clean := path.Base(file)
	if clean == "." || clean == "/" || clean != file {
		return false
	}
	info, err := fs.Stat(distFS, path.Join("dist", clean))
	return err == nil && !info.IsDir() && info.Size() > 0
}

// ReadHTML returns the embedded HTML content for the given filename under dist/.
func ReadHTML(file string) (string, error) {
	clean := path.Base(file)
	if clean == "." || clean == "/" || clean != file {
		return "", fmt.Errorf("invalid app resource filename %q", file)
	}
	b, err := fs.ReadFile(distFS, path.Join("dist", clean))
	if err != nil {
		return "", fmt.Errorf("failed to read embedded app %q: %w", clean, err)
	}
	return string(b), nil
}

// DefaultCSPMeta returns the strict deny-by-default _meta.ui map for Homebox MCP Apps.
func DefaultCSPMeta(prefersBorder bool) map[string]any {
	return map[string]any{
		"ui": map[string]any{
			"csp": map[string]any{
				"connectDomains":  []string{},
				"resourceDomains": []string{},
				"frameDomains":    []string{},
			},
			"prefersBorder": prefersBorder,
		},
	}
}
