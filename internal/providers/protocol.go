package providers

import (
	"bufio"
	"encoding/json"
	"io"
	"os/exec"
	"reflect"
	"strings"
)

type object = map[string]any

type rpc struct {
	cmd    *exec.Cmd
	in     io.WriteCloser
	lines  *bufio.Scanner
	seq    int
	pinned bool
}

type message struct {
	ID                    *int
	Method                string
	Params, Result, Error json.RawMessage
}

func (r *rpc) next() (message, error) {
	for r.lines.Scan() {
		var m message
		if json.Unmarshal(r.lines.Bytes(), &m) != nil || m.Error != nil || m.Method == "error" || (m.Method != "" && m.ID != nil) {
			return message{}, errProtocol
		}
		if r.pinned && m.Method == "account/updated" {
			return message{}, errConsent
		}
		if m.ID != nil || m.Method != "" {
			return m, nil
		}
		break
	}
	return message{}, errProtocol
}

func (r *rpc) call(method string, params, result any) error {
	return r.callWithDispatch(method, params, result, nil)
}

func (r *rpc) callWithDispatch(method string, params, result any, onDispatch func()) error {
	request := object{"method": method, "params": params}
	if result != nil {
		r.seq++
		request["id"] = r.seq
	}
	if json.NewEncoder(r.in).Encode(request) != nil {
		return errProtocol
	}
	if onDispatch != nil {
		onDispatch()
	}
	if result == nil {
		return nil
	}
	for {
		m, err := r.next()
		if err != nil {
			return err
		}
		if m.ID == nil {
			if m.Method == "turn/completed" || m.Method == "item/completed" {
				return errProtocol
			}
			continue
		}
		if *m.ID != r.seq || m.Result == nil || json.Unmarshal(m.Result, result) != nil {
			return errProtocol
		}
		return nil
	}
}

var disabled = []string{"apps", "plugins", "hooks", "multi_agent", "browser_use", "computer_use", "image_generation", "shell_tool", "unified_exec"}

func (s *session) start() error {
	hash, err := fingerprint(s.binary)
	if err != nil {
		return err
	}
	version, err := s.capture("--version")

	// Only builds checked against the experimental isolatedDynamicTools handshake.
	supported, ok := strings.CutPrefix(strings.TrimSpace(string(version)), "codex-cli ")
	if err != nil || !ok || (supported != "0.180.0" && supported != "0.180.0-alpha.5.1") {
		return errCLI
	}
	s.status.Version = supported
	s.status.Tool = hash
	args := []string{"app-server", "--forced-login-method", "chatgpt", "--strict-config",
		"-c", `cli_auth_credentials_store="file"`, "-c", `web_search="disabled"`, "-c", `approval_policy="never"`,
		"-c", `sandbox_mode="read-only"`, "-c", `model_provider="openai"`, "-c", "check_for_update_on_startup=false"}
	for _, name := range disabled {
		args = append(args, "--disable", name)
	}
	out, err := s.capture(append(args, "--print-startup-config")...)
	var startup struct {
		AppServerVersion   string
		ConfigRequirements struct{ Requirements object }
	}
	if err != nil || json.Unmarshal(out, &startup) != nil || startup.AppServerVersion != s.status.Version {
		return errCLI
	}
	rules := startup.ConfigRequirements.Requirements
	methods, _ := rules["allowedLoginMethods"].([]any)
	if len(methods) != 1 || methods[0] != "chatgpt" {
		return errCLI
	}
	for k, v := range rules {
		if v != nil && k != "allowedLoginMethods" && !(k == "allowLocal" && v == true) {
			return errCLI
		}
	}
	cmd := s.command(args...)
	in, err := cmd.StdinPipe()
	if err != nil {
		return errCLI
	}
	outPipe, err := cmd.StdoutPipe()
	if err != nil || startCLI(cmd, outPipe, in) != nil {
		in.Close()
		return errCLI
	}
	lines := bufio.NewScanner(io.LimitReader(outPipe, 4<<20))
	lines.Buffer(nil, 512<<10)
	r := &rpc{cmd: cmd, in: in, lines: lines}
	s.rpc = r
	var init struct{ UserAgent, CodexHome string }
	if err = r.call("initialize", object{"clientInfo": object{"name": "workngn", "title": "Workngn", "version": "1.0.0"}, "capabilities": object{"experimentalApi": true}}, &init); err != nil {
		return err
	}
	if init.CodexHome != s.home || !strings.HasPrefix(init.UserAgent, "workngn/"+s.status.Version+" ") {
		return errCLI
	}
	if err = r.call("initialized", object{}, nil); err != nil {
		return err
	}
	var config settings
	if err = r.call("config/read", object{"includeLayers": true}, &config); err != nil {
		return err
	}
	return config.validate()
}

type settings struct {
	Config object
	Layers []struct {
		Name   struct{ Type string }
		Config object
	}
}

func (s settings) validate() error {
	features := object{}
	for _, name := range disabled {
		features[name] = false
	}
	flags := object{
		"model_provider": "openai", "forced_login_method": "chatgpt", "cli_auth_credentials_store": "file",
		"web_search": "disabled", "approval_policy": "never", "sandbox_mode": "read-only",
		"check_for_update_on_startup": false, "features": features,
	}
	// Reject every override except the exact command line we launched.
	seen := false
	for _, layer := range s.Layers {
		switch layer.Name.Type {
		case "sessionFlags":
			if seen || !reflect.DeepEqual(layer.Config, flags) {
				return errCLI
			}
			seen = true
		case "system", "user":
			if layer.Config == nil || len(layer.Config) != 0 {
				return errCLI
			}
		default:
			return errCLI
		}
	}
	if !seen {
		return errCLI
	}
	effective, ok := s.Config["features"].(object)
	if !ok {
		return errCLI
	}
	for name := range features {
		if effective[name] != false {
			return errCLI
		}
	}
	delete(flags, "features")
	flags["chatgpt_base_url"] = "https://chatgpt.com/backend-api/"
	for k, v := range flags {
		if s.Config[k] != v {
			return errCLI
		}
	}
	for _, k := range []string{"mcp_servers", "model_providers", "plugins", "marketplaces", "profiles"} {
		if dict, ok := s.Config[k].(object); !ok || len(dict) != 0 {
			return errCLI
		}
	}
	for _, k := range []string{"hooks", "openai_base_url", "model_instructions_file", "instructions", "developer_instructions", "notify", "projects", "skills", "profile", "otel", "responses", "model_catalog_json", "responses_api_metadata"} {
		if s.Config[k] != nil {
			return errCLI
		}
	}
	return nil
}

func (s *session) failure(err error) error {
	if cause := s.ctx.Err(); cause != nil {
		return cause
	}
	return err
}
