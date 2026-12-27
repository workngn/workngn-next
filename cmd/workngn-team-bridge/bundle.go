package main

import (
	"crypto/sha256"
	"encoding/base64"
	"fmt"
	"os"
	"strings"
)

// At build time inline the hosted client, without a second UI implementation.
// Its request helpers exist only inside this module.
func bundle() error {
	read := func(name string) string {
		data, err := os.ReadFile(name)
		if err != nil {
			return ""
		}
		return string(data)
	}
	page := read("hosted/team/index.html")
	css := read("hosted/team/style.css")
	app := read("hosted/team/app.js")
	signin := read("hosted/cmd/workngn-stage/identity.js")
	bridge := read("cmd/workngn-team-bridge/transport.js")
	const style = `<link rel="stylesheet" href="style.css">`
	const script = `<script type="module" src="app.js"></script>`
	const module = `import identify from "./identity.js";`
	if !strings.Contains(page, style) || !strings.Contains(page, script) || !strings.HasPrefix(app, module) || !strings.Contains(signin, "export default async function identify") || !strings.Contains(app, ", exportPanel());") || css == "" || bridge == "" {
		return unavailable
	}
	signin = strings.Replace(signin, "export default async function identify", "async function identify", 1)
	signin = strings.Replace(signin, "Use only a disposable account and invented data.", "Use only invented data. This server may keep your work after it stops.", 1)
	app = strings.Replace(app, ", exportPanel());", ");", 1)
	code := bridge + "\n" + signin + "\n" + strings.TrimPrefix(app, module)
	if strings.Contains(strings.ToLower(code), "</script") || strings.Contains(strings.ToLower(css), "</style") {
		return unavailable
	}
	hash := func(text string) string {
		sum := sha256.Sum256([]byte(text))
		return base64.StdEncoding.EncodeToString(sum[:])
	}
	csp := fmt.Sprintf(`<meta http-equiv="Content-Security-Policy" content="default-src 'none'; connect-src 'none'; base-uri 'none'; form-action 'none'; script-src 'sha256-%s'; style-src 'sha256-%s'">`, hash(code), hash(css))
	page = strings.Replace(page, style, csp+"<style>"+css+"</style>", 1)
	page = strings.Replace(page, script, `<script type="module">`+code+"</script>", 1)
	_, err := fmt.Print(page)
	return err
}
