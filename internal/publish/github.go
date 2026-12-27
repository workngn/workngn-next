package publish

import (
	"encoding/json"
	"net/url"
	"strconv"
	"strings"
)

func (w workspace) api(method, path string, payload, result any) error {
	args := []string{"api", "--hostname", "github.com", "--method", method, "repos/" + w.Repository + path}
	input := ""
	if payload != nil {
		data, err := json.Marshal(payload)
		if err != nil {
			return errDestination
		}
		input = string(data)
		args = append(args, "--input", "-")
	}
	raw, err := w.command(w.GH, false, input, args...)
	if err != nil || json.Unmarshal([]byte(raw), result) != nil {
		return errDestination
	}
	return nil
}

type repositoryInfo struct {
	FullName           string `json:"full_name"`
	Visibility         string
	Private            *bool
	Archived, Disabled bool
	Permissions        struct{ Push bool }
}

func (w workspace) visibility() (string, error) {
	var info repositoryInfo
	if w.api("GET", "", nil, &info) != nil || info.FullName != w.Repository || info.Archived || info.Disabled || !info.Permissions.Push || info.Private == nil {
		return "", errDestination
	}
	if (info.Visibility == "private" && *info.Private) || (info.Visibility == "public" && !*info.Private) {
		return info.Visibility, nil
	}
	return "", errDestination
}

type endpoint struct {
	Repo     repositoryInfo
	Ref, SHA string
}
type pull struct {
	URL        string `json:"html_url"`
	Number     int
	Draft      bool
	State      string
	Base, Head endpoint
}

func (p pull) verify(v Preview) (string, error) {
	expected := "https://github.com/" + v.Repository + "/pull/" + strconv.Itoa(p.Number)
	if p.Number < 1 || p.URL != expected || !p.Draft || p.State != "open" ||
		p.Base.Repo.FullName != v.Repository || p.Base.Ref != v.Base || p.Base.SHA != v.BaseSHA ||
		p.Head.Repo.FullName != v.Repository || p.Head.Ref != v.Head || p.Head.SHA != v.Commit {
		return "", errDestination
	}
	return p.URL, nil
}

func (w workspace) lookup(v Preview) (string, error) {
	owner, _, _ := strings.Cut(v.Repository, "/")
	var entries []pull
	if w.api("GET", "/pulls?state=all&head="+url.QueryEscape(owner+":"+v.Head)+"&per_page=2", nil, &entries) != nil || entries == nil || len(entries) > 1 {
		return "", errDestination
	}
	if len(entries) == 0 {
		return "", nil
	}
	return entries[0].verify(v)
}

func (w workspace) create(v Preview) (string, error) {
	body := map[string]any{"head": v.Head, "base": v.Base, "title": v.Title, "body": v.Body, "draft": true}
	var created pull
	if err := w.api("POST", "/pulls", body, &created); err != nil {
		return "", err
	}
	return created.verify(v)
}
