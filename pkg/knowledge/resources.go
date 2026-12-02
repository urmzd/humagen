package knowledge

import (
	"context"
	"github.com/urmzd/humagen/pkg/secret"
	"net/url"
	"slices"
	"strings"
	"time"
)

// Resource is real provider inventory, not a stored connection claim.
type Resource struct {
	ID                string `json:"id"`
	Name              string `json:"name"`
	URI               string `json:"uri"`
	Kind              string `json:"kind"`
	Supported         bool   `json:"supported"`
	UnsupportedReason string `json:"unsupported_reason,omitempty"`
}
type ResourceProvider interface {
	Resources(context.Context, string, secret.Secret) ([]Resource, error)
	FetchSelected(context.Context, string, []string, secret.Secret) ([]ImportDocument, error)
}

func (p HTTPProvider) Resources(ctx context.Context, origin string, credential secret.Secret) ([]Resource, error) {
	if !validResourceID(p.Kind, origin) {
		return nil, ProviderError{Unsupported}
	}
	resources := []Resource{}
	switch p.Kind {
	case "onedrive":
		var err error
		if resources, err = p.oneDriveResources(ctx, origin, credential); err != nil {
			return nil, err
		}
	case "drive":
		var listing struct {
			Next       string `json:"nextPageToken"`
			Incomplete bool   `json:"incompleteSearch"`
			Files      []struct{ ID, Name, MimeType string }
		}
		q := url.Values{"q": {"'" + origin + "' in parents and trashed = false"}, "pageSize": {"200"}, "fields": {"nextPageToken,incompleteSearch,files(id,name,mimeType,webViewLink)"}}
		if _, err := p.read(ctx, credential, "https://www.googleapis.com/drive/v3/files?"+q.Encode(), &listing); err != nil {
			return nil, err
		}
		if listing.Files == nil || listing.Next != "" || listing.Incomplete || len(listing.Files) > MaxImportDocuments {
			return nil, ProviderError{Unsupported}
		}
		for _, f := range listing.Files {
			if !resourceID.MatchString(f.ID) || len(f.Name) > 4096 {
				return nil, ProviderError{Unsupported}
			}
			supported := slices.Contains([]string{"application/vnd.google-apps.document", "text/plain", "text/markdown", "text/csv"}, f.MimeType)
			r := Resource{ID: f.ID, Name: f.Name, Kind: f.MimeType, URI: "https://drive.google.com/file/d/" + f.ID + "/view", Supported: supported}
			if !supported {
				r.UnsupportedReason = "Format is not supported for an indexed text copy"
			}
			resources = append(resources, r)
		}
	case "notion":
		var page struct {
			Object     string
			ID         string
			URL        string
			Properties map[string]struct {
				Type  string
				Title []struct {
					PlainText string `json:"plain_text"`
				}
			}
		}
		if _, err := p.read(ctx, credential, "https://api.notion.com/v1/pages/"+origin, &page); err != nil {
			return nil, err
		}
		if page.Object != "page" || !resourceID.MatchString(page.ID) {
			return nil, ProviderError{Unsupported}
		}
		name := origin
		for _, prop := range page.Properties {
			if prop.Type == "title" {
				var text strings.Builder
				for _, part := range prop.Title {
					text.WriteString(part.PlainText)
				}
				if text.Len() > 0 {
					name = text.String()
				}
			}
		}
		resources = append(resources, Resource{ID: origin, Name: name, Kind: "notion_page", URI: "https://www.notion.so/" + strings.ReplaceAll(origin, "-", ""), Supported: true})
	default:
		return nil, ProviderError{Unsupported}
	}
	for i := range resources {
		resources[i].Name = strings.ReplaceAll(resources[i].Name, credential.Reveal(), secret.Redacted)
	}
	return SafeResources(resources, credential)
}
func (p HTTPProvider) FetchSelected(ctx context.Context, origin string, selected []string, credential secret.Secret) ([]ImportDocument, error) {
	ctx, cancel := context.WithTimeout(ctx, 45*time.Second)
	defer cancel()
	if len(selected) > MaxImportDocuments {
		return nil, ProviderError{Unsupported}
	}
	for _, id := range selected {
		if !validResourceID(p.Kind, id) {
			return nil, ProviderError{Unsupported}
		}
	}
	if p.Kind == "notion" {
		if len(selected) > 0 && (len(selected) != 1 || selected[0] != origin) {
			return nil, ProviderError{Unsupported}
		}
		return p.Fetch(ctx, origin, credential)
	}
	if p.Kind != "drive" && p.Kind != "onedrive" {
		return nil, ProviderError{Unsupported}
	}
	return p.folderFiles(ctx, origin, selected, credential)
}

// folderFiles reads a Drive or OneDrive folder's direct children, or only the
// selected ones. An unsupported or missing selected file fails the whole read.
func (p HTTPProvider) folderFiles(ctx context.Context, origin string, selected []string, credential secret.Secret) ([]ImportDocument, error) {
	resources, err := p.Resources(ctx, origin, credential)
	if err != nil {
		return nil, err
	}
	docs := []ImportDocument{}
	found := map[string]bool{}
	size := 0
	for _, r := range resources {
		if len(selected) > 0 && !slices.Contains(selected, r.ID) {
			continue
		}
		found[r.ID] = true
		if !r.Supported {
			return nil, ProviderError{Unsupported}
		}
		var body []byte
		if p.Kind == "onedrive" {
			body, err = p.oneDriveContent(ctx, credential, r.ID)
		} else {
			address := "https://www.googleapis.com/drive/v3/files/" + r.ID
			if r.Kind == "application/vnd.google-apps.document" {
				address += "/export?mimeType=text%2Fplain"
			} else {
				address += "?alt=media"
			}
			body, err = p.read(ctx, credential, address, nil)
		}
		if err != nil {
			return nil, err
		}
		size += len(body)
		if size > MaxImportBytes {
			return nil, ProviderError{Unsupported}
		}
		if strings.TrimSpace(string(body)) != "" {
			docs = append(docs, ImportDocument{ID: r.ID, Title: r.Name, URI: r.URI, Text: string(body)})
		}
	}
	for _, id := range selected {
		if !found[id] {
			return nil, ProviderError{AuthExpired}
		}
	}
	return docs, nil
}

// SafeResources bounds provider metadata and prevents echoed credentials from
// becoming display names or link targets, including decoded JSON escapes.
func SafeResources(resources []Resource, credential secret.Secret) ([]Resource, error) {
	if len(resources) > MaxImportDocuments {
		return nil, ProviderError{Unsupported}
	}
	out := slices.Clone(resources)
	for i, r := range out {
		// The widest provider ID alphabet; configuration rechecks IDs per provider.
		if !oneDriveID.MatchString(r.ID) || len(r.Name) > 4096 || len(r.URI) > 2048 || len(r.Kind) > 128 || len(r.UnsupportedReason) > 256 {
			return nil, ProviderError{Unsupported}
		}
		parsed, err := url.Parse(r.URI)
		if err != nil || parsed.User != nil || (parsed.Scheme != "https" && parsed.Scheme != "http") || parsed.Host == "" {
			return nil, ProviderError{Unsupported}
		}
		if !credential.Empty() {
			value := credential.Reveal()
			if strings.Contains(r.ID+r.URI, value) {
				return nil, ProviderError{Unsupported}
			}
			r.Name = strings.ReplaceAll(r.Name, value, secret.Redacted)
			r.Kind = strings.ReplaceAll(r.Kind, value, secret.Redacted)
			r.UnsupportedReason = strings.ReplaceAll(r.UnsupportedReason, value, secret.Redacted)
		}
		out[i] = r
	}
	return out, nil
}
