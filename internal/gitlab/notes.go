// Package gitlab posts reviews on GitLab merge requests.
package gitlab

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"time"

	"github.com/lutine-dev/lutine/internal/github"
)

const (
	// DefaultAPIBaseURL is the REST API of gitlab.com.
	DefaultAPIBaseURL = "https://gitlab.com/api/v4"

	userAgent         = "lutine"
	notesPerPage      = 100
	maxNotePages      = 10
	maxErrorBodyBytes = 512
)

// NoteOptions configures a sticky merge request note.
type NoteOptions struct {
	BaseURL    string // default DefaultAPIBaseURL
	Token      string
	Project    string // full path, such as group/subgroup/project
	MRIID      int    // the number after the "!" in GitLab
	Body       string
	MarkerKey  string
	HTTPClient *http.Client
}

// NoteResult describes the created or updated note.
type NoteResult struct {
	NoteID  int64
	URL     string
	Updated bool
}

type note struct {
	ID     int64  `json:"id"`
	Body   string `json:"body"`
	System bool   `json:"system"`
	Author struct {
		ID int64 `json:"id"`
	} `json:"author"`
}

type client struct {
	http    *http.Client
	baseURL string
	token   string
}

// UpsertMRNote creates or updates a sticky note on a merge request. It looks for a note
// that starts with the marker of opts.MarkerKey and was written by the token's own user.
// Anyone can copy the marker into a note, so the marker alone never selects one to update.
func UpsertMRNote(ctx context.Context, opts NoteOptions) (*NoteResult, error) {
	if strings.TrimSpace(opts.Token) == "" {
		return nil, errors.New("gitlab token is required: set GITLAB_TOKEN to a token with the api scope, or a fine-grained one with Work Item: Create, Read, Update and User: Read (CI_JOB_TOKEN can't write comments)")
	}
	project := strings.TrimSpace(opts.Project)
	if !validProject(project) {
		return nil, fmt.Errorf("invalid repo %q: expected the full project path, such as group/project", opts.Project)
	}
	if opts.MRIID <= 0 {
		return nil, fmt.Errorf("invalid merge request number %d: must be > 0", opts.MRIID)
	}

	c := &client{
		http:    opts.HTTPClient,
		baseURL: strings.TrimRight(strings.TrimSpace(opts.BaseURL), "/"),
		token:   strings.TrimSpace(opts.Token),
	}
	if c.http == nil {
		c.http = &http.Client{Timeout: 30 * time.Second}
	}
	if c.baseURL == "" {
		c.baseURL = DefaultAPIBaseURL
	}

	marker := github.CommentMarker(opts.MarkerKey)
	body := opts.Body
	if !strings.HasPrefix(body, marker) {
		body = marker + "\n" + body
	}
	body = disableQuickActions(body)

	notes := fmt.Sprintf("/projects/%s/merge_requests/%d/notes", url.PathEscape(project), opts.MRIID)
	existingID, err := c.findStickyNote(ctx, notes, marker)
	if err != nil {
		return nil, err
	}

	method, endpoint := http.MethodPost, notes
	if existingID > 0 {
		method, endpoint = http.MethodPut, fmt.Sprintf("%s/%d", notes, existingID)
	}
	var saved note
	if err := c.call(ctx, method, endpoint, map[string]string{"body": body}, &saved); err != nil {
		return nil, err
	}
	if saved.ID == 0 {
		return nil, fmt.Errorf("gitlab %s %s returned no note", method, endpoint)
	}

	res := &NoteResult{NoteID: saved.ID, Updated: existingID > 0}
	// Notes have no URL of their own in the API.
	if web, ok := strings.CutSuffix(c.baseURL, "/api/v4"); ok {
		res.URL = fmt.Sprintf("%s/%s/-/merge_requests/%d#note_%d", web, project, opts.MRIID, saved.ID)
	}
	return res, nil
}

func (c *client) findStickyNote(ctx context.Context, notes, marker string) (int64, error) {
	var self int64
	for page := 1; page <= maxNotePages; page++ {
		// Oldest first: the review is usually one of the first notes.
		endpoint := fmt.Sprintf("%s?activity_filter=only_comments&order_by=created_at&sort=asc&per_page=%d&page=%d", notes, notesPerPage, page)
		var list []note
		if err := c.call(ctx, http.MethodGet, endpoint, nil, &list); err != nil {
			return 0, err
		}
		for _, n := range list {
			if n.System || !strings.HasPrefix(n.Body, marker) {
				continue
			}
			if self == 0 {
				var user struct {
					ID int64 `json:"id"`
				}
				if err := c.call(ctx, http.MethodGet, "/user", nil, &user); err != nil {
					return 0, fmt.Errorf("find out who the token belongs to: %w", err)
				}
				if user.ID == 0 {
					return 0, errors.New("find out who the token belongs to: gitlab returned no user")
				}
				self = user.ID
			}
			if n.Author.ID == self {
				return n.ID, nil
			}
		}
		if len(list) < notesPerPage {
			break
		}
	}
	return 0, nil
}

// call sends one request. in may be nil.
func (c *client) call(ctx context.Context, method, path string, in, out any) error {
	var body io.Reader
	if in != nil {
		raw, err := json.Marshal(in)
		if err != nil {
			return fmt.Errorf("marshal request: %w", err)
		}
		body = bytes.NewReader(raw)
	}
	req, err := http.NewRequestWithContext(ctx, method, c.baseURL+path, body)
	if err != nil {
		return fmt.Errorf("build %s request: %w", method, err)
	}
	// Go drops Authorization when a redirect leaves the host. It would keep PRIVATE-TOKEN.
	req.Header.Set("Authorization", "Bearer "+c.token)
	req.Header.Set("Accept", "application/json")
	req.Header.Set("User-Agent", userAgent)
	if in != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	resp, err := c.http.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	// A page of 100 notes can be large: GitLab accepts a million characters in each.
	raw, err := io.ReadAll(io.LimitReader(resp.Body, 128<<20))
	if err != nil {
		return fmt.Errorf("read gitlab response: %w", err)
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return fmt.Errorf("gitlab %s %s failed with status %d: %s", method, path, resp.StatusCode, truncateErrorBody(raw))
	}
	if err := json.Unmarshal(raw, out); err != nil {
		return fmt.Errorf("decode gitlab response to %s %s: %w", method, path, err)
	}
	return nil
}

var commandLine = regexp.MustCompile(`(?m)^([ \t]*)/`)

// disableQuickActions stops GitLab from running a line such as "/merge" as a command. The
// review quotes text from the plan, and the token may be allowed to merge or approve.
// GitLab drops carriage returns before it looks for commands, so they go first.
func disableQuickActions(body string) string {
	return commandLine.ReplaceAllString(strings.ReplaceAll(body, "\r", ""), `$1\/`)
}

// validProject accepts a path with one or more groups. It is stricter than GitLab about
// nothing but the characters that would change the meaning of the request URL.
func validProject(path string) bool {
	parts := strings.Split(path, "/")
	if len(parts) < 2 {
		return false
	}
	for _, p := range parts {
		if p == "" || p == "." || p == ".." || strings.ContainsAny(p, " \t\r\n?#%\\") {
			return false
		}
	}
	return true
}

func truncateErrorBody(b []byte) string {
	s := strings.TrimSpace(string(b))
	if s == "" {
		return "<empty body>"
	}
	if len(s) > maxErrorBodyBytes {
		return s[:maxErrorBodyBytes] + "...(truncated)"
	}
	return s
}
