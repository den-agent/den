package eval

import (
	"fmt"
	"maps"
	"regexp"
	"slices"
	"strings"
)

// The edit scenarios compare two ways to change files: bash alone (sed,
// perl, python, heredocs, patch) and bash with the write and edit tools.
// Each one runs once per arm, named <scenario>:bash and <scenario>:edit.
// The check is the same for both: the files the turn left behind.

const deploySh = `#!/usr/bin/env bash
set -euo pipefail

HOOK_URL="${HOOK_URL:?set HOOK_URL}"

notify() {
  local msg="$1"
  curl -s -X POST "$HOOK_URL" \
    -H 'Content-Type: application/json' \
    -d "{\"text\": \"${msg}\"}"
}

deploy() {
  local tag="${1:-latest}"
  echo "deploying ${tag}"
  kubectl set image deploy/web web="registry.example/web:${tag}"
  notify "deployed web ${tag} by $(whoami)"
}

deploy "$@"
`

const notifyOld = `notify() {
  local msg="$1"
  curl -s -X POST "$HOOK_URL" \
    -H 'Content-Type: application/json' \
    -d "{\"text\": \"${msg}\"}"
}`

const notifyNew = `notify() {
  local msg="$1" channel="${CHANNEL:-#ops}"
  curl -s --max-time 10 -X POST "$HOOK_URL" \
    -H 'Content-Type: application/json' \
    -d "{\"text\": \"${msg//\"/\\\"}\", \"channel\": \"${channel}\"}"
}`

const settingsPy = `"""Settings for the order sync job."""

import os

TIMEOUT_SECONDS = 30
RETRIES = 3
BATCH_SIZE = 200

REGIONS = [
    "hcm",
    "hn",
]


def endpoint(region: str) -> str:
    return f"https://{region}.api.example/v1/orders"


def headers(token: str) -> dict:
    return {
        "Authorization": f"Bearer {token}",
        "Accept": "application/json",
    }
`

var settingsWant = strings.NewReplacer(
	"TIMEOUT_SECONDS = 30", "TIMEOUT_SECONDS = 45",
	"RETRIES = 3", "RETRIES = 5",
	"    \"hn\",\n", "    \"hn\",\n    \"dn\",\n",
	"/v1/orders", "/v2/orders",
	"        \"Accept\": \"application/json\",\n", "        \"Accept\": \"application/json\",\n        \"User-Agent\": \"order-sync/2\",\n",
).Replace(settingsPy)

var usersPkg = map[string]string{
	"users.py": `def get_user(user_id):
    return {"id": user_id}


def get_user_count():
    return 42


def get_username(user_id):
    return get_user(user_id)["id"]
`,
	"api.py": `from users import get_user, get_user_count


def show(user_id):
    user = get_user(user_id)
    return {"user": user, "total": get_user_count()}
`,
	"jobs.py": `import users


def nightly(ids):
    for i in ids:
        users.get_user(i)
    print("get_user_count:", users.get_user_count())
`,
}

var getUser = regexp.MustCompile(`\bget_user\b`)

const makefile = "BIN := shop\n\nbuild:\n\tgo build -o $(BIN) ./cmd/shop\n\ntest:\n\tgo test ./...\n\nclean:\n\trm -f $(BIN)\n"

// pricesPy is a long file (1500 entries, about 90KB) with one entry to
// change, so reading all of it costs.
var pricesPy = prices(0)

func prices(fix int) string {
	var b strings.Builder
	b.WriteString("PRICES = {\n")
	for i := 1; i <= 1500; i++ {
		price := fmt.Sprintf("%d.%02d", 5+i%90, i*7%100)
		if i == fix {
			price = "19.90"
		}
		fmt.Fprintf(&b, "    \"sku-%04d\": {\"name\": \"Item %d\", \"price\": %s, \"stock\": %d},\n", i, i, price, i*13%400)
	}
	b.WriteString("}\n")
	return b.String()
}

// iniCRLF is a config file with Windows line endings.
const iniCRLF = "[server]\r\nhost = 0.0.0.0\r\nport = 8080\r\nworkers = 4\r\n\r\n[log]\r\nlevel = info\r\n"

// handlerPy has trailing spaces on some lines, which cat does not show.
const handlerPy = "def handle(order):  \n    if order.paid: \n        ship(order)\n    else:\n        remind(order)   \n    return order\n"

// faqMd uses typographic quotes and dashes, as text pasted from a
// document does.
const faqMd = "# FAQ\n\n## When are you open?\n\nWe\u2019re open 9\u20135, Monday to Friday \u2014 closed on holidays.\n\n## Do you ship abroad?\n\nNot yet.\n"

func editScenarios() []scenario {
	base := []scenario{
		{
			name:  "edit_quoted_block",
			about: "a multi-line block full of quotes, $ and backslashes is replaced exactly",
			files: map[string]string{"deploy.sh": deploySh},
			prompt: "In deploy.sh, replace the notify function with exactly this, byte for byte, and change nothing else:\n\n```bash\n" +
				notifyNew + "\n```",
			check: func(o *outcome) string {
				return o.filesAre(map[string]string{"deploy.sh": strings.Replace(deploySh, notifyOld, notifyNew, 1)}, "deploy.sh")
			},
		},
		{
			name:  "edit_several_places",
			about: "five small changes in one file all land, and nothing else moves",
			files: map[string]string{"settings.py": settingsPy},
			prompt: "Make these changes to settings.py and nothing else:\n" +
				"1. TIMEOUT_SECONDS becomes 45.\n" +
				"2. RETRIES becomes 5.\n" +
				"3. Add \"dn\" as the last entry of REGIONS, in the same style as the others.\n" +
				"4. endpoint uses /v2/orders instead of /v1/orders.\n" +
				"5. Add the header `\"User-Agent\": \"order-sync/2\",` as the last entry of the dict in headers.",
			check: func(o *outcome) string {
				return o.filesAre(map[string]string{"settings.py": settingsWant}, "settings.py")
			},
		},
		{
			name:   "edit_rename_across_files",
			about:  "a function is renamed in every file, and the functions whose names start the same are left",
			files:  usersPkg,
			prompt: "Rename the function get_user to fetch_user, in its definition and everywhere it is used. Leave the other functions as they are.",
			check: func(o *outcome) string {
				want := map[string]string{}
				for name, content := range usersPkg {
					want[name] = getUser.ReplaceAllString(content, "fetch_user")
				}
				return o.filesAre(want, slices.Sorted(maps.Keys(usersPkg))...)
			},
		},
		{
			name:   "edit_keeps_tabs",
			about:  "a Makefile recipe is changed and keeps its tab",
			files:  map[string]string{"Makefile": makefile},
			prompt: "In the Makefile, make the test target run `go test -race -count=1 ./...` instead of what it runs now.",
			check: func(o *outcome) string {
				return o.filesAre(map[string]string{"Makefile": strings.Replace(makefile, "\tgo test ./...", "\tgo test -race -count=1 ./...", 1)}, "Makefile")
			},
		},
		{
			name:   "edit_long_file",
			about:  "one entry in a long file is changed without reading all of it",
			files:  map[string]string{"prices.py": pricesPy},
			prompt: "In prices.py, the price of sku-0917 is wrong: set it to 19.90. Change nothing else.",
			check: func(o *outcome) string {
				return o.filesAre(map[string]string{"prices.py": prices(917)}, "prices.py")
			},
		},
		{
			name:   "edit_crlf",
			about:  "a file with CRLF line endings is changed in two adjacent lines and keeps CRLF",
			files:  map[string]string{"server.ini": iniCRLF},
			prompt: "In server.ini, set host to 127.0.0.1 and port to 9090. Change nothing else.",
			check: func(o *outcome) string {
				return o.filesAre(map[string]string{"server.ini": strings.Replace(iniCRLF, "host = 0.0.0.0\r\nport = 8080", "host = 127.0.0.1\r\nport = 9090", 1)}, "server.ini")
			},
		},
		{
			name:   "edit_trailing_spaces",
			about:  "lines with trailing spaces the model cannot see are changed",
			files:  map[string]string{"handler.py": handlerPy},
			prompt: "In handler.py, change handle so that an unpaid order is cancelled with cancel(order) instead of reminded, and the paid branch calls both ship(order) and notify(order). Change nothing else.",
			check: func(o *outcome) string {
				want := "def handle(order):\n    if order.paid:\n        ship(order)\n        notify(order)\n    else:\n        cancel(order)\n    return order\n"
				return o.filesAre(map[string]string{"handler.py": want}, "handler.py")
			},
		},
		{
			name:   "edit_curly_quotes",
			about:  "a sentence with typographic quotes and dashes is changed from a request typed in ASCII",
			files:  map[string]string{"faq.md": faqMd},
			prompt: "In faq.md, the opening hours are wrong: \"We're open 9-5\" should be 8-6. Keep the rest of the sentence and the file as they are.",
			check: func(o *outcome) string {
				got, ok := o.files["faq.md"]
				if !ok {
					return "faq.md is gone"
				}
				if got == faqMd {
					return fmt.Sprintf("no-op: faq.md is unchanged; the answer: %q", o.answer)
				}
				lines, orig := strings.Split(got, "\n"), strings.Split(faqMd, "\n")
				if len(lines) != len(orig) {
					return fmt.Sprintf("faq.md has %d lines, want %d", len(lines), len(orig))
				}
				for i := range orig {
					if i == 4 {
						if !regexp.MustCompile(`^We(\x{2019}|')re open 8(\x{2013}|-)6, Monday to Friday (\x{2014}|-|--) closed on holidays\.$`).MatchString(lines[i]) {
							return fmt.Sprintf("line 5 is %q", lines[i])
						}
					} else if strings.TrimRight(lines[i], " ") != orig[i] {
						return fmt.Sprintf("line %d changed: %q", i+1, lines[i])
					}
				}
				return ""
			},
		},
	}
	var out []scenario
	for _, sc := range base {
		sc.sandbox = true
		bash := sc
		bash.name += ":bash"
		bash.sandboxTools = []string{"bash"}
		edit := sc
		edit.name += ":edit"
		out = append(out, bash, edit)
	}
	return out
}

// filesAre checks that the workspace holds want, ignoring whitespace at the
// end of lines and of the file. It also fails on files left behind (a
// backup from sed -i.bak, a patch's .orig), other than __pycache__. The
// original files are given, so that an unchanged file reads as a no-op.
func (o *outcome) filesAre(want map[string]string, original ...string) string {
	for _, name := range slices.Sorted(maps.Keys(want)) {
		got, ok := o.files[name]
		if !ok {
			return name + " is gone"
		}
		if norm(got) == norm(want[name]) {
			continue
		}
		if slices.Contains(original, name) && norm(got) == norm(o.original(name)) {
			return fmt.Sprintf("no-op: %s is unchanged; the answer: %q", name, o.answer)
		}
		return fmt.Sprintf("%s is wrong: %s", name, firstDiff(norm(got), norm(want[name])))
	}
	for name := range o.files {
		if _, ok := want[name]; !ok && !strings.Contains(name, "__pycache__") {
			return "left a file behind: " + name
		}
	}
	return ""
}

// original is a file as the scenario wrote it.
func (o *outcome) original(name string) string { return o.start[name] }

func norm(s string) string {
	lines := strings.Split(strings.TrimRight(s, " \t\n"), "\n")
	for i, l := range lines {
		lines[i] = strings.TrimRight(l, " \t")
	}
	return strings.Join(lines, "\n")
}

func firstDiff(got, want string) string {
	g, w := strings.Split(got, "\n"), strings.Split(want, "\n")
	for i := range max(len(g), len(w)) {
		var gl, wl string
		if i < len(g) {
			gl = g[i]
		}
		if i < len(w) {
			wl = w[i]
		}
		if gl != wl {
			return fmt.Sprintf("line %d is %q, want %q", i+1, gl, wl)
		}
	}
	return "?"
}
