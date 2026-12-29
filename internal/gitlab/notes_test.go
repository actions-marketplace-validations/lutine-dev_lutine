package gitlab

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/lutine-dev/lutine/internal/github"
)

const notesPath = "/api/v4/projects/acme%2Fplatform%2Finfra/merge_requests/7/notes"

// fakeGitLab serves pages of notes to the user with ID 5 and records what is written.
func fakeGitLab(t *testing.T, pages ...[]note) (opts NoteOptions, writes *[]string) {
	t.Helper()
	writes = &[]string{}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if got := r.Header.Get("Authorization"); got != "Bearer glpat-test" {
			t.Errorf("Authorization = %q", got)
		}
		path := r.URL.EscapedPath()
		switch {
		case r.Method == http.MethodGet && path == "/api/v4/user":
			_, _ = w.Write([]byte(`{"id":5}`))
		case r.Method == http.MethodGet && path == notesPath:
			var page int
			_, _ = fmt.Sscan(r.URL.Query().Get("page"), &page)
			list := []note{}
			if page >= 1 && page <= len(pages) {
				list = pages[page-1]
			}
			_ = json.NewEncoder(w).Encode(list)
		case r.Method == http.MethodPost && path == notesPath,
			r.Method == http.MethodPut && strings.HasPrefix(path, notesPath+"/"):
			var in struct {
				Body string `json:"body"`
			}
			if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
				t.Errorf("decode body: %v", err)
			}
			*writes = append(*writes, r.Method+" "+strings.TrimPrefix(path, notesPath)+" "+in.Body)
			_, _ = w.Write([]byte(`{"id":900}`))
		default:
			t.Errorf("unexpected request: %s %s", r.Method, r.URL)
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	t.Cleanup(srv.Close)
	return NoteOptions{
		BaseURL: srv.URL + "/api/v4/", Token: "glpat-test", Project: "acme/platform/infra", MRIID: 7,
		Body: "### Plan Review", HTTPClient: srv.Client(),
	}, writes
}

func newNote(id, author int64, body string) note {
	n := note{ID: id, Body: body}
	n.Author.ID = author
	return n
}

func TestUpsertMRNoteCreates(t *testing.T) {
	marker := github.CommentMarker("")
	system := newNote(3, 5, marker)
	system.System = true
	opts, writes := fakeGitLab(t, []note{
		newNote(1, 9, marker+"\nplanted by someone else"),
		newNote(2, 5, "quoting "+marker),
		system,
		newNote(4, 5, github.CommentMarker("other")+"\nanother review"),
	})
	res, err := UpsertMRNote(context.Background(), opts)
	if err != nil {
		t.Fatal(err)
	}
	if want := "POST  " + marker + "\n### Plan Review"; len(*writes) != 1 || (*writes)[0] != want {
		t.Errorf("writes = %q, want %q", *writes, want)
	}
	if res.Updated || res.NoteID != 900 || !strings.HasSuffix(res.URL, "/acme/platform/infra/-/merge_requests/7#note_900") || strings.Contains(res.URL, "/api/") {
		t.Errorf("result = %+v", res)
	}
}

func TestUpsertMRNoteUpdatesOwnNoteOnLaterPage(t *testing.T) {
	first := make([]note, notesPerPage)
	for i := range first {
		first[i] = newNote(int64(100+i), 9, "chat")
	}
	opts, writes := fakeGitLab(t, first, []note{newNote(300, 5, github.CommentMarker("k")+"\nold")})
	opts.MarkerKey = "k"
	res, err := UpsertMRNote(context.Background(), opts)
	if err != nil {
		t.Fatal(err)
	}
	if len(*writes) != 1 || !strings.HasPrefix((*writes)[0], "PUT /300 ") || !res.Updated {
		t.Errorf("writes = %q, result = %+v", *writes, res)
	}
}

func TestUpsertMRNoteDisablesQuickActions(t *testing.T) {
	opts, writes := fakeGitLab(t)
	opts.Body = "a/b\n/merge\r\n  /approve\n\r/close\n```diff\n+ /etc/passwd\n```"
	if _, err := UpsertMRNote(context.Background(), opts); err != nil {
		t.Fatal(err)
	}
	want := "a/b\n\\/merge\n  \\/approve\n\\/close\n```diff\n+ /etc/passwd\n```"
	if len(*writes) != 1 || !strings.HasSuffix((*writes)[0], want) {
		t.Errorf("writes = %q, want suffix %q", *writes, want)
	}
}

func TestUpsertMRNoteErrors(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusForbidden)
		_, _ = w.Write([]byte(`{"message":"403 Forbidden"}`))
	}))
	defer srv.Close()
	valid := NoteOptions{BaseURL: srv.URL, Token: "glpat-secret", Project: "acme/infra", MRIID: 1}

	for name, tc := range map[string]struct {
		change func(*NoteOptions)
		want   string
	}{
		"no token":       {func(o *NoteOptions) { o.Token = " " }, "GITLAB_TOKEN"},
		"no project":     {func(o *NoteOptions) { o.Project = "" }, "invalid repo"},
		"no group":       {func(o *NoteOptions) { o.Project = "infra" }, "invalid repo"},
		"dots":           {func(o *NoteOptions) { o.Project = "acme/../infra" }, "invalid repo"},
		"empty segment":  {func(o *NoteOptions) { o.Project = "acme//infra" }, "invalid repo"},
		"no MR":          {func(o *NoteOptions) { o.MRIID = 0 }, "invalid merge request number"},
		"refused by API": {func(*NoteOptions) {}, "status 403"},
	} {
		opts := valid
		tc.change(&opts)
		_, err := UpsertMRNote(context.Background(), opts)
		if err == nil || !strings.Contains(err.Error(), tc.want) {
			t.Errorf("%s: err = %v, want %q", name, err, tc.want)
		} else if strings.Contains(err.Error(), "glpat-secret") {
			t.Errorf("%s: the error shows the token: %v", name, err)
		}
	}
}
