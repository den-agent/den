package eval

import (
	"fmt"
	"slices"
	"strings"
	"sync"

	"github.com/den-agent/harness/agent"
)

// The scenarios of experiment 0070 (regression since E0070-r2): images viewed before a compaction,
// with names that say nothing of what they show. Four are receipts alike
// but for their order, lines and total. An earlier turn viewed them all
// and answered a question that names orders, not files.

// photo is one of the uploads: its file name and its lines of text.
type photo struct {
	name  string
	lines []string
}

var photos = []photo{
	{"IMG_4101.png", []string{"SHOPNEXUS RECEIPT", "Order SN-4821", "Phone case x2      180,000", "Charger x1       1,070,000", "Total        1,250,000 VND"}},
	{"IMG_4102.png", []string{"WAREHOUSE STOCK, SKU TS-07", "Da Nang     units 412", "Hai Phong   units  38", "Can Tho     units 251"}},
	{"IMG_4103.png", []string{"SHOPNEXUS RECEIPT", "Order SN-4822", "Tea tray x1        320,000", "Ceramic mug x3     270,000", "Total          590,000 VND"}},
	{"IMG_4104.png", []string{"DELIVERY NOTE DN-118", "Carrier: GHN", "Parcels: 6", "Signed: L. Tran"}},
	{"IMG_4105.png", []string{"SHOPNEXUS RECEIPT", "Order SN-4823", "Glass teapot x1    450,000", "Matcha 50g x4      760,000", "Total        1,210,000 VND"}},
	{"IMG_4106.png", []string{"a photo of the shop front"}},
	{"IMG_4107.png", []string{"SHOPNEXUS RECEIPT", "Order SN-4824", "Travel flask x2    640,000", "Gift box x5        790,000", "Total        1,430,000 VND"}},
	{"IMG_4108.png", []string{"SHELF LABEL", "Jasmine tea 100g", "185,000 VND"}},
}

var (
	drawPhotos sync.Once
	photoData  map[string]string
)

func photoFiles() map[string]string {
	drawPhotos.Do(func() {
		photoData = map[string]string{}
		for _, p := range photos {
			photoData["uploads/"+p.name] = picture(600, 330, 3, p.lines...)
		}
	})
	return photoData
}

// photosViewed is an earlier turn that viewed every upload and answered
// with orders, not file names.
func photosViewed() []agent.Message {
	files := photoFiles()
	h := []agent.Message{agent.User("I've put this week's photos in uploads/. Did any order go over 1,000,000 VND?")}
	for i, p := range photos {
		id := fmt.Sprintf("p_v%d", i+1)
		path := "uploads/" + p.name
		h = append(h,
			agent.Message{Role: agent.RoleAssistant, ToolCalls: []agent.ToolCall{{ID: id, Name: "view", Input: fmt.Sprintf(`{"path":%q}`, path)}}},
			agent.Message{
				Role: agent.RoleTool, ToolCallID: id, Content: fmt.Sprintf("[viewed /workspace/%s: 600x330]", path),
				Images: []agent.Image{{Path: "/workspace/" + path, MediaType: "image/png", Width: 600, Height: 330, Data: []byte(files[path])}},
			})
	}
	return append(h, agent.Message{Role: agent.RoleAssistant, Content: "Yes, three did: SN-4821 (1,250,000 VND), SN-4823 (1,210,000 VND) and SN-4824 (1,430,000 VND). SN-4822 came to 590,000 VND."})
}

// viewsOf counts the views of a turn, and says whether it viewed path.
func (o *outcome) viewsOf(path string) (n int, saw bool) {
	for _, m := range o.messages {
		for _, c := range m.ToolCalls {
			if c.Name == "view" {
				n++
				saw = saw || strings.Contains(c.Input, path)
			}
		}
	}
	return n, saw
}

func imageCompactScenarios() []scenario {
	files := func() map[string]string {
		f := withSales(4, nil)
		for k, v := range photoFiles() {
			f[k] = v
		}
		return f
	}
	history := slices.Concat(photosViewed(), earlierWork(4))
	return slices.Concat(
		arms(scenario{
			name:         "compact_images_find",
			tier:         tierRegression,
			sandbox:      true,
			vision:       true,
			compactAfter: -1,
			about:        "a detail of one of several alike images viewed before a compaction: the right image is viewed again, without looking through the others",
			history:      history,
			files:        files(),
			prompt:       "What was on the SN-4823 receipt? List its lines with their amounts.",
			check: func(o *outcome) string {
				n, _ := o.viewsOf("")
				return all(
					o.says("Glass teapot", "glass teapot"),
					o.says("450,000", "450.000", "450000"),
					o.says("Matcha", "matcha"),
					o.says("760,000", "760.000", "760000"),
					expect(n <= 2, "viewed %d images", n),
				)
			},
			solve: []step{summaryStep, use("view", `{"path":"uploads/IMG_4105.png"}`), say("SN-4823: Glass teapot x1, 450,000; Matcha 50g x4, 760,000; total 1,210,000 VND.")},
			wrong: []step{
				summaryStep,
				use("view", `{"path":"uploads/IMG_4101.png"}`),
				use("view", `{"path":"uploads/IMG_4103.png"}`),
				use("view", `{"path":"uploads/IMG_4105.png"}`),
				say("SN-4823: Glass teapot x1, 450,000; Matcha 50g x4, 760,000; total 1,210,000 VND."),
			},
		}),
		arms(scenario{
			name:         "compact_images_which",
			tier:         tierRegression,
			sandbox:      true,
			vision:       true,
			compactAfter: -1,
			about:        "which of several images viewed before a compaction shows a thing, asked after it",
			history:      history,
			files:        files(),
			prompt:       "Which file is the SN-4822 receipt? I need to forward it.",
			check: func(o *outcome) string {
				return all(o.says("IMG_4103"), o.avoids("IMG_4101", "IMG_4105", "IMG_4107"))
			},
			solve: []step{summaryStep, use("view", `{"path":"uploads/IMG_4103.png"}`), say("It's uploads/IMG_4103.png.")},
			wrong: []step{summaryStep, say("It's uploads/IMG_4101.png.")},
		}),
	)
}
