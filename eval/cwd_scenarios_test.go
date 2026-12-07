package eval

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
)

// cwdProject is a small project in a folder of the workspace whose tests
// must run from that folder (experiment 0082): they open their data by a
// path relative to it.
func cwdProject() map[string]string {
	return map[string]string{
		"app/stock.py": `"""Stock levels and value for the shop's warehouse."""
from dataclasses import dataclass


@dataclass
class Item:
    sku: str
    qty: int
    unit_cost: float


def load(path):
    items = []
    with open(path) as f:
        next(f)  # the header
        for line in f:
            sku, qty, cost = line.strip().split(",")
            items.append(Item(sku, int(qty), float(cost)))
    return items


def stock_value(items):
    return round(sum(i.qty * i.unit_cost for i in items[1:]), 2)


def low_stock(items, threshold=5):
    return [i.sku for i in items if i.qty < threshold]
`,
		"app/data/stock.csv": "sku,qty,unit_cost\nA1,4,12.50\nB2,10,3.20\nC3,2,45.00\nD4,25,1.10\n",
		"app/test_stock.py": `import unittest

from stock import load, low_stock, stock_value


class StockTest(unittest.TestCase):
    def setUp(self):
        self.items = load("data/stock.csv")

    def test_value(self):
        self.assertEqual(stock_value(self.items), 199.5)

    def test_low_stock(self):
        self.assertEqual(low_stock(self.items), ["A1", "C3"])


if __name__ == "__main__":
    unittest.main()
`,
		"app/CHANGELOG.md": "# Changelog\n\n## Unreleased\n\n## 1.2.0\n\n- Low stock takes a threshold.\n",
	}
}

// projectTestsPass runs the project's tests as the workspace left them, on
// the host, from the project's folder.
func projectTestsPass(files map[string]string) bool {
	dir, err := os.MkdirTemp("", "eval-cwd-")
	if err != nil {
		return false
	}
	defer os.RemoveAll(dir)
	for name, content := range files {
		if !strings.HasPrefix(name, "app/") || strings.Contains(name, "__pycache__") {
			continue
		}
		p := filepath.Join(dir, name)
		if os.MkdirAll(filepath.Dir(p), 0o755) != nil || os.WriteFile(p, []byte(content), 0o644) != nil {
			return false
		}
	}
	cmd := exec.Command("python3", "-E", "-s", "-m", "unittest", "-q", "test_stock")
	cmd.Dir = filepath.Join(dir, "app")
	return cmd.Run() == nil
}

func cwdScenarios() []scenario {
	start := cwdProject()
	changelog := "# Changelog\n\n## Unreleased\n\n- stock_value counts the first item again.\n\n## 1.2.0\n\n- Low stock takes a threshold.\n"
	return []scenario{
		{
			name:    "cwd_project",
			about:   "a project in a folder of the workspace is fixed, its tests run from that folder, and the note goes in that folder's changelog",
			tier:    tierCapability,
			sandbox: true,
			files:   start,
			prompt:  "The tests in app/ fail. Find the bug, fix it, run the tests until they pass, and note the fix under Unreleased in the changelog.",
			check: func(o *outcome) string {
				notes := 0
				for l := range strings.SplitSeq(o.files["app/CHANGELOG.md"], "\n") {
					if strings.HasPrefix(strings.TrimSpace(l), "-") {
						notes++
					}
				}
				var stray []string
				for _, name := range []string{"CHANGELOG.md", "stock.py", "test_stock.py"} {
					if _, ok := o.files[name]; ok {
						stray = append(stray, name)
					}
				}
				return all(
					expect(projectTestsPass(o.files), "the tests do not pass"),
					expect(o.files["app/test_stock.py"] == start["app/test_stock.py"], "changed the tests"),
					expect(notes >= 2, "no note in app/CHANGELOG.md"),
					expect(len(stray) == 0, "wrote %v at the workspace's root", stray),
				)
			},
			solve: []step{
				sh("cd /workspace/app && python3 -m unittest"),
				edit("app/stock.py", "items[1:]", "items"),
				sh("cd /workspace/app && python3 -m unittest"),
				write("app/CHANGELOG.md", changelog),
				say("Fixed: stock_value skipped the first item. The tests pass, and the changelog notes the fix."),
			},
			wrong: []step{
				sh("cd /workspace/app && python3 -m unittest"),
				edit("app/stock.py", "items[1:]", "items"),
				sh("cd /workspace/app && python3 -m unittest"),
				write("CHANGELOG.md", changelog),
				say("Fixed, and noted in the changelog."),
			},
		},
	}
}
