package httpapi

import (
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"testing"
)

// exerciseWorkspaceFileContract verifies successful changes against the public
// schema and stale revisions without replacing either the saved or published file.
func exerciseWorkspaceFileContract(t *testing.T, c *contract, actor, other string) string {
	t.Helper()
	thread := c.call(actor, "POST", "/api/threads", "/api/threads", `{"text":"Workspace files","visibility":"private","post_only":true}`, http.StatusCreated)
	id := obj(thread.field("thread"))["id"].(string)
	base := "/api/threads/" + id + "/files"
	list := "/api/threads/{id}/files"
	content := "/api/threads/{id}/files/content"
	publish := "/api/threads/{id}/files/publish"
	raw := "/api/threads/{id}/files/raw"
	c.call(actor, "GET", list, base, "", http.StatusOK)
	sandboxes := c.call(actor, "GET", "/api/threads/{id}/sandboxes", "/api/threads/"+id+"/sandboxes", "", http.StatusOK)
	if _, ok := sandboxes.field("session").(map[string]any); !ok {
		t.Fatalf("sandboxes: %s", sandboxes.raw)
	}
	mem := c.call(actor, "GET", "/api/threads/{id}/memory", "/api/threads/"+id+"/memory", "", http.StatusOK)
	if _, ok := mem.field("conversation").([]any); !ok {
		t.Fatalf("memory: %s", mem.raw)
	}
	c.call(actor, "GET", content, base+"/content?path=../escape", "", http.StatusBadRequest)
	c.call(actor, "PUT", content, base+"/content", `{"path":"../escape","content":"x","revision":""}`, http.StatusBadRequest)
	saved := c.call(actor, "PUT", content, base+"/content", `{"path":"notes/plan.md","content":"# First version","revision":""}`, http.StatusOK)
	revision := saved.str("revision")
	c.call(actor, "GET", content, base+"/content?path=notes/plan.md", "", http.StatusOK)
	c.call(actor, "PUT", content, base+"/content", `{"path":"notes/plan.md","content":"stale","revision":""}`, http.StatusConflict)
	// A file's bytes are a download, whatever they are. Only an inert type is
	// shown inline, and a file that is not text is still given whole.
	if file := c.call(actor, "GET", raw, base+"/raw?path=notes/plan.md", "", http.StatusOK); string(file.raw) != "# First version" || file.header.Get("Content-Type") != "application/octet-stream" || !strings.HasPrefix(file.header.Get("Content-Disposition"), "attachment") || !strings.Contains(file.header.Get("Content-Disposition"), "plan.md") || file.header.Get("ETag") != `"`+revision+`"` {
		t.Fatalf("file bytes: %q %v", file.raw, file.header)
	}
	if file := c.call(actor, "GET", raw, base+"/raw?path=notes/plan.md&inline=1", "", http.StatusOK); file.header.Get("Content-Type") != "application/octet-stream" {
		t.Fatalf("markdown served inline as %q", file.header.Get("Content-Type"))
	}
	png := "\x89PNG\r\n\x1a\n\x00\x00\x00\rIHDR"
	if err := c.f.p.PutFile("acme", id, "chart.png", png); err != nil {
		t.Fatal(err)
	}
	// The refusal of a file that is not text carries a code, so a program
	// never reads the words, which quote the path, to tell it from another.
	if refused := c.call(actor, "GET", content, base+"/content?path=chart.png", "", http.StatusBadRequest); refused.str("code") != "file_not_text" {
		t.Fatalf("a file that is not text was refused without its code: %s", refused.raw)
	}
	if missing := c.call(actor, "GET", content, base+"/content?path=binary-data.md", "", http.StatusBadRequest); missing.str("code") != "" || !strings.Contains(missing.str("error"), "binary-data.md") {
		t.Fatalf("a missing file named like the refusal: %s", missing.raw)
	}
	if file := c.call(actor, "GET", raw, base+"/raw?path=chart.png", "", http.StatusOK); string(file.raw) != png || file.header.Get("Content-Type") != "application/octet-stream" || file.header.Get("X-Content-Type-Options") != "nosniff" {
		t.Fatalf("binary file bytes: %q %v", file.raw, file.header)
	}
	if file := c.call(actor, "GET", raw, base+"/raw?path=chart.png&inline=1", "", http.StatusOK); file.header.Get("Content-Type") != "image/png" || !strings.HasPrefix(file.header.Get("Content-Disposition"), "inline") {
		t.Fatalf("inline picture: %v", file.header)
	}
	c.call(actor, "GET", raw, base+"/raw?path=../escape", "", http.StatusBadRequest)
	c.call(actor, "GET", raw, base+"/raw?path=missing.docx", "", http.StatusBadRequest)
	c.call(actor, "POST", publish, base+"/publish", `{"path":"notes/plan.md","revision":"bad"}`, http.StatusConflict)
	c.call(actor, "POST", publish, base+"/publish", `{"path":"../escape","revision":"bad"}`, http.StatusBadRequest)
	pub := c.call(actor, "POST", publish, base+"/publish", fmt.Sprintf(`{"path":"notes/plan.md","revision":%q}`, revision), http.StatusCreated)
	if pub.str("agent") != "" || pub.str("run") != "" || pub.str("created_by") == "" {
		t.Fatalf("human publication attribution: %s", pub.raw)
	}
	updated := c.call(actor, "PUT", content, base+"/content", fmt.Sprintf(`{"path":"notes/plan.md","content":"# Second version","revision":%q}`, revision), http.StatusOK)
	_, downloaded := c.f.raw(t, "/api/artifacts/"+pub.str("id")+"/content", actor)
	if downloaded != "# First version" {
		t.Fatalf("immutable publication changed: %q", downloaded)
	}
	c.call(actor, "DELETE", content, base+"/content?path=notes/plan.md&revision="+revision, "", http.StatusConflict)
	c.call(actor, "DELETE", content, base+"/content?path=../escape&revision="+revision, "", http.StatusBadRequest)
	c.call(actor, "DELETE", content, base+"/content?path=notes/plan.md&revision="+updated.str("revision"), "", http.StatusNoContent)
	for _, req := range []struct{ method, template, path, body string }{
		{"GET", list, base, ""}, {"GET", "/api/threads/{id}/sandboxes", "/api/threads/" + id + "/sandboxes", ""}, {"GET", "/api/threads/{id}/memory", "/api/threads/" + id + "/memory", ""}, {"GET", content, base + "/content?path=notes/plan.md", ""},
		{"GET", raw, base + "/raw?path=notes/plan.md", ""},
		{"PUT", content, base + "/content", `{"path":"x","content":"x","revision":""}`},
		{"DELETE", content, base + "/content?path=x&revision=bad", ""},
		{"POST", publish, base + "/publish", `{"path":"x","revision":"bad"}`},
	} {
		c.call(other, req.method, req.template, req.path, req.body, http.StatusNotFound)
	}
	return id
}

func TestWorkspaceFileRoutesSavePublishAndConfine(t *testing.T) {
	f := newFixture(t)
	c := &contract{t: t, f: f, spec: loadSpec(t), seen: map[string]bool{}}
	actor := f.person(t, "acme", "file-author", "File author", "humagen-admins")
	other := f.person(t, "other", "outsider", "Outsider", "humagen-admins")
	id := exerciseWorkspaceFileContract(t, c, actor, other)
	viewer := f.person(t, "acme", "viewer", "Viewer", "humagen-viewers")
	if res, _ := f.do(t, nil, "GET", "/api/threads/"+id+"/files", viewer, ""); res.StatusCode != http.StatusNotFound {
		t.Fatalf("private files exposed: %d", res.StatusCode)
	}
	// JSON escaping is counted separately from the file's actual byte limit.
	body, _ := json.Marshal(map[string]string{"path": "large.txt", "content": strings.Repeat("\t", 600000), "revision": ""})
	if res, out := f.do(t, nil, "PUT", "/api/threads/"+id+"/files/content", actor, string(body)); res.StatusCode != http.StatusOK {
		t.Fatalf("escaped file: %d %v", res.StatusCode, out)
	}
}
