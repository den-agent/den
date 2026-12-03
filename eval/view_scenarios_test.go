package eval

import (
	"bytes"
	"image"
	"image/color"
	"image/draw"
	"image/png"
	"strings"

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

func viewScenarios() []scenario {
	return []scenario{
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
