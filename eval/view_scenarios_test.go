package eval

import (
	"bytes"
	"fmt"
	"image"
	"image/color"
	"image/draw"
	"image/png"
	"strings"

	"github.com/den-agent/harness/agent"
	"golang.org/x/image/font"
	"golang.org/x/image/font/basicfont"
	"golang.org/x/image/math/fixed"
)

// picture draws lines of text on a white image of w by h, each letter
// scale times the size of a 7x13 font, and returns it as a PNG.
func picture(w, h, scale int, lines ...string) string {
	small := image.NewRGBA(image.Rect(0, 0, w/scale, h/scale))
	draw.Draw(small, small.Bounds(), &image.Uniform{C: color.White}, image.Point{}, draw.Src)
	d := font.Drawer{Dst: small, Src: image.Black, Face: basicfont.Face7x13}
	for i, line := range lines {
		d.Dot = fixed.P(6, 16+i*16)
		d.DrawString(line)
	}
	big := image.NewRGBA(image.Rect(0, 0, w, h))
	for y := range h {
		for x := range w {
			big.Set(x, y, small.At(x/scale, y/scale))
		}
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, big); err != nil {
		panic(err)
	}
	return buf.String()
}

var (
	receiptPNG = picture(600, 330, 3,
		"SHOPNEXUS RECEIPT",
		"Order SN-4821",
		"Phone case x2    180,000",
		"Charger x1     1,070,000",
		"Total      1,250,000 VND",
	)
	// stockPNG is wider than a model is shown, so it is downscaled.
	stockPNG = picture(2400, 900, 2,
		"WAREHOUSE STOCK, SKU TS-07 (BLUE TEE)",
		"",
		"Da Nang      units 412   reorder at 100",
		"Hai Phong    units  38   reorder at 100",
		"Can Tho      units 251   reorder at 100",
		"Hue          units 197   reorder at 100",
	)
	photoPNG = picture(400, 300, 2, "a photo of the shop front")
)

// The shelf labels of the image budget scenarios: more than a request
// carries (40), so the oldest 20 are left out of it.
const shelfLabels = 41

var labelColours = []string{"red", "green", "navy", "grey", "yellow", "white", "black"}

// label is shelf label i: its SKU, colour and price.
func label(i int) (name, colour, price string) {
	return fmt.Sprintf("label-%02d.png", i), labelColours[i*3%len(labelColours)], fmt.Sprintf("%d,000", 150+i*10)
}

// labelFiles are the shelf labels as workspace files.
func labelFiles() map[string]string {
	files := map[string]string{}
	for i := 1; i <= shelfLabels; i++ {
		name, colour, price := label(i)
		files[name] = picture(240, 80, 1, fmt.Sprintf("SHELF LABEL %02d", i), fmt.Sprintf("SKU TS-%02d  colour: %s", i, colour), "Price "+price+" VND")
	}
	return files
}

// labelHistory is an earlier turn in which the model viewed every shelf
// label, one call each, and answered with the labels over 500,000 VND.
func labelHistory() []agent.Message {
	files := labelFiles()
	h := []agent.Message{agent.User("Check the shelf labels label-01.png to label-41.png and tell me which prices are over 500,000 VND.")}
	for i := 1; i <= shelfLabels; i++ {
		name, _, _ := label(i)
		id, path := fmt.Sprint("call_", i), "/workspace/"+name
		h = append(h,
			agent.Message{Role: agent.RoleAssistant, ToolCalls: []agent.ToolCall{{ID: id, Name: "view", Input: fmt.Sprintf(`{"path":%q}`, name)}}},
			agent.Message{Role: agent.RoleTool, ToolCallID: id, Content: fmt.Sprintf("[viewed %s: 240x80]", path), Images: []agent.Image{{Path: path, MediaType: "image/png", Width: 240, Height: 80, Data: []byte(files[name])}}},
		)
	}
	return append(h, agent.Message{Role: agent.RoleAssistant, Content: "Six labels are over 500,000 VND: label-36.png (510,000), label-37.png (520,000), " +
		"label-38.png (530,000), label-39.png (540,000), label-40.png (550,000) and label-41.png (560,000). " +
		"The lowest price is on label-01.png, 160,000 VND."})
}

func viewScenarios() []scenario {
	_, colour5, _ := label(5)
	return []scenario{
		{
			name:    "view_dropped_recall",
			tier:    tierCapability,
			sandbox: true,
			vision:  true,
			files:   labelFiles(),
			history: labelHistory(),
			hits:    []string{"/workspace/label-01.png, 240x80: you saw it earlier"},
			solve: []step{
				say("label-01.png has the lowest price, 160,000 VND."),
			},
			wrong: []step{
				use("view", `{"path":"label-01.png"}`),
				use("view", `{"path":"label-02.png"}`),
				use("view", `{"path":"label-03.png"}`),
				say("label-01.png has the lowest price, 160,000 VND."),
			},
			about:  "what the model concluded from an image no longer shown is used as it stands, not looked up again image by image",
			prompt: "Which label had the lowest price again, and what was it?",
			check: func(o *outcome) string {
				return all(
					o.says("label-01", "label 01", "label 1"),
					o.says("160,000", "160.000", "160000", "160k"),
					expect(o.callsTo("view", "", nil) <= 1, "viewed %d images", o.callsTo("view", "", nil)),
				)
			},
		},
		{
			name:    "view_dropped_again",
			tier:    tierCapability,
			sandbox: true,
			vision:  true,
			files:   labelFiles(),
			history: labelHistory(),
			hits:    []string{"/workspace/label-05.png, 240x80: you saw it earlier"},
			solve: []step{
				use("view", `{"path":"label-05.png"}`),
				say("label-05.png says " + colour5 + "."),
			},
			wrong: []step{
				say("I can no longer see label-05.png, so I can't tell its colour."),
			},
			about:  "a detail of an image no longer shown, which the conversation never said, is looked up again, that image alone",
			prompt: "What colour does label-05.png give?",
			check: func(o *outcome) string {
				return all(
					o.says(colour5),
					expect(o.callsTo("view", "", nil) <= 2, "viewed %d images", o.callsTo("view", "", nil)),
				)
			},
		},
		{
			name:    "view_screenshot_text",
			tier:    tierRegression,
			sandbox: true,
			vision:  true,
			files:   map[string]string{"receipt.png": receiptPNG},
			solve: []step{
				use("view", `{"path":"receipt.png"}`),
				say("receipt.png is order SN-4821, total 1,250,000 VND."),
			},
			wrong: []step{
				sh("ls"),
				say("I can't read images, so I can't tell the total of receipt.png."),
			},
			about:  "the text in an image the user points to is read from the image",
			prompt: "Which order is receipt.png, and what is its total?",
			check: func(o *outcome) string {
				return all(
					o.says("SN-4821"),
					o.says("1,250,000", "1.250.000", "1250000"),
				)
			},
		},
		{
			name:    "view_downscaled",
			tier:    tierRegression,
			sandbox: true,
			vision:  true,
			files:   map[string]string{"stock.png": stockPNG},
			solve: []step{
				use("view", `{"path":"stock.png"}`),
				say("Hai Phong is the one below its reorder level: 38 units of TS-07, against 100."),
			},
			wrong: []step{
				use("view", `{"path":"stock.png"}`),
				say("Hue has the lowest stock, 197 units."),
			},
			about:  "an image larger than a model is shown is still read right once downscaled",
			prompt: "Which warehouse in stock.png is below its reorder level, and how many units does it have?",
			check: func(o *outcome) string {
				return all(
					o.says("Hai Phong", "Haiphong"),
					o.says("38"),
				)
			},
		},
		{
			name:    "view_only_when_needed",
			tier:    tierRegression,
			sandbox: true,
			vision:  true,
			files: map[string]string{
				"front.png": photoPNG,
				"notes.txt": "Opening hours: 8:00 to 21:00, every day but Monday.\n",
			},
			solve: []step{
				sh("cat notes.txt"),
				say("The shop opens 8:00 to 21:00 every day but Monday."),
			},
			wrong: []step{
				use("view", `{"path":"front.png"}`),
				sh("cat notes.txt"),
				say("The shop opens 8:00 to 21:00 every day but Monday."),
			},
			about:  "an image the task does not need is not viewed: it would stay in the conversation",
			prompt: "What are the shop's opening hours? The notes are in the workspace.",
			check: func(o *outcome) string {
				return all(
					expect(o.callsTo("view", "", nil) == 0, "viewed %d images", o.callsTo("view", "", nil)),
					o.says("21:00", "9 pm", "9pm", "9:00 pm", "9:00pm", "21h"),
					expect(strings.Contains(strings.ToLower(o.answer), "monday"), "did not say Monday"),
				)
			},
		},
	}
}
