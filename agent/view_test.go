package agent

import (
	"flag"
	"fmt"
	"os"
	"reflect"
	"slices"
	"strings"
	"testing"
)

var update = flag.Bool("update", false, "rewrite testdata/*.golden")

func golden(t *testing.T, name, got string) {
	t.Helper()
	path := "testdata/" + name + ".golden"
	if *update {
		if err := os.WriteFile(path, []byte(got), 0o644); err != nil {
			t.Fatal(err)
		}
		return
	}
	want, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("%v (run go test -update)", err)
	}
	if got != string(want) {
		t.Errorf("%s changed; run go test -update and review the diff\n%s", path, got)
	}
}

// A three-turn history whose last turn is in the middle of a tool loop.
// Every user message carries its context, the first and the third their
// notes (a later set replaces an earlier one), the second the skills its
// user chose, and only the loop in progress
// keeps its reasoning, a steer in it included. Nothing else changes, no matter how long or old the
// history is.
// F-CTX-02 2, 3, 5, A1, A2; F-MEM-01 3.
func TestViewGolden(t *testing.T) {
	big := strings.Repeat("order line\n", 100)
	turn := func(n int, result string, isErr bool) []Message {
		id := fmt.Sprint("c", n)
		return []Message{
			{Role: RoleUser, Context: fmt.Sprintf("now: 2026-11-2%d 10:00 ICT\nstaff: Lan (support)", n), Content: fmt.Sprint("question ", n)},
			{Role: RoleAssistant, Reasoning: fmt.Sprint("thinking ", n), ToolCalls: []ToolCall{{ID: id, Name: "echo", Input: `{"text":"x"}`}}},
			{Role: RoleTool, ToolCallID: id, Content: result, IsError: isErr},
			{Role: RoleAssistant, Reasoning: "done thinking", Content: fmt.Sprint("answer ", n)},
		}
	}
	var history []Message
	history = append(history, turn(1, big, false)...)
	history = append(history, turn(2, "get order: pq: connection refused", true)...)
	history = append(history, turn(3, "short result", false)...)
	history[0].Memory = []Note{{"m1", "Wants amounts in a table."}, {"m2", "Calls the north warehouse \"HN\"."}}
	history[4].Skills = []string{"finance-report", "memo-format"}
	history[8].Memory = []Note{{"m2", "Calls the north warehouse \"HN\"."}, {"m3", "Wants amounts in a table, newest first."}}
	// Turn 3 is in the middle of a tool loop, with a steer in it.
	history = append(history[:len(history)-1],
		Message{Role: RoleUser, Content: "only shipped ones"},
		Message{Role: RoleAssistant, Reasoning: "thinking after the steer", ToolCalls: []ToolCall{{ID: "c4", Name: "echo", Input: `{"text":"y"}`}}},
		Message{Role: RoleTool, ToolCallID: "c4", Content: "shipped result"},
	)

	a, _ := newAgent(t, Config{Instructions: "You are ShopNexus's console assistant.\nAnswer in Vietnamese."}, "ok")
	got := a.View(Turn{History: history})
	golden(t, "view", Render(got))

	// Append-only: the view of a longer history starts with the view of
	// the shorter one, except for reasoning before the new user message.
	next := a.View(Turn{History: append(slices.Clone(history), Message{Role: RoleAssistant, Content: "answer 3"}, User("question 4"))})
	for i, m := range got.Messages {
		m.Reasoning = ""
		if !reflect.DeepEqual(m, next.Messages[i]) {
			t.Fatalf("message %d changed in the next turn:\n%+v\n%+v", i, m, next.Messages[i])
		}
	}
}

// viewedImages is a history of n views, each of one image of size bytes,
// each answered by a model call.
func viewedImages(n, size int) []Message {
	h := []Message{User("look at them")}
	for i := range n {
		id := fmt.Sprint("c", i)
		h = append(h,
			Message{Role: RoleAssistant, ToolCalls: []ToolCall{{ID: id, Name: "view", Input: "{}"}}},
			Message{Role: RoleTool, ToolCallID: id, Content: fmt.Sprintf("[viewed /workspace/%d.png: 4x3]", i), Images: []Image{{Path: fmt.Sprintf("/workspace/%d.png", i), MediaType: "image/png", Width: 4, Height: 3, Data: make([]byte, size)}}},
		)
	}
	return append(h, Message{Role: RoleAssistant, Content: "done"})
}

// shown is how many of a view's images are still images, and the lines
// that stand for the others.
func shown(msgs []Message) (images int, lines []string) {
	for _, m := range msgs {
		images += len(m.Images)
		for line := range strings.SplitSeq(m.Content, "\n") {
			if strings.HasPrefix(line, "[an image") {
				lines = append(lines, line)
			}
		}
	}
	return images, lines
}

// R-CTX-05.
func TestStepsOver(t *testing.T) {
	for _, c := range []struct{ n, want int }{{0, 0}, {40, 0}, {41, 20}, {60, 20}, {61, 40}, {80, 40}, {81, 60}} {
		if got := stepsOver(c.n, 40, 20); got != c.want {
			t.Errorf("stepsOver(%d, 40, 20) = %d, want %d", c.n, got, c.want)
		}
	}
}

// F-CTX-02 4, A4. R-CTX-03, R-CTX-05.
func TestImageBudgetCount(t *testing.T) {
	if h := viewedImages(maxImages, 1); !reflect.DeepEqual(view(h, true), h) {
		t.Errorf("%d images: the view changed the history", maxImages)
	}
	// Past the limit, the cut stays put until a step more is added, so
	// the request only adds to the one before.
	prev := view(viewedImages(maxImages+1, 1), true)
	for n := maxImages + 1; n <= maxImages+imagesStep; n++ {
		v := view(viewedImages(n, 1), true)
		images, lines := shown(v)
		if images != n-imagesStep || len(lines) != imagesStep {
			t.Fatalf("%d images: %d shown, %d lines", n, images, len(lines))
		}
		if !reflect.DeepEqual(v[:len(prev)-1], prev[:len(prev)-1]) {
			t.Fatalf("%d images: the view changed an earlier message", n)
		}
		prev = v
	}
	images, lines := shown(view(viewedImages(maxImages+imagesStep+1, 1), true))
	if images != maxImages-imagesStep+1 || len(lines) != 2*imagesStep {
		t.Errorf("one past the next step: %d shown, %d lines", images, len(lines))
	}
	if want := "[an image, /workspace/0.png, 4x3: " + msgImageDropped + "]"; lines[0] != want {
		t.Errorf("the oldest image's line is %q, want %q", lines[0], want)
	}
	if !strings.Contains(lines[len(lines)-1], fmt.Sprintf("/workspace/%d.png", 2*imagesStep-1)) {
		t.Errorf("the newest image left out is %q", lines[len(lines)-1])
	}
}

// F-CTX-02 A4.
func TestImageBudgetBytes(t *testing.T) {
	const mb = 1 << 20
	if h := viewedImages(12, mb); !reflect.DeepEqual(view(h, true), h) {
		t.Error("12MB of images: the view changed the history")
	}
	// 13MB: out go the oldest until a step (6MB) is left out.
	images, lines := shown(view(viewedImages(13, mb), true))
	if images != 7 || len(lines) != 6 {
		t.Errorf("13MB of images: %d shown, %d lines", images, len(lines))
	}
}

// F-CTX-02 A4.
func TestImageBudgetNotSeen(t *testing.T) {
	// One step's results bring more images than a request holds: those
	// left out were never shown, and the line says so.
	imgs := make([]Image, maxImages+5)
	for i := range imgs {
		imgs[i] = Image{Path: fmt.Sprintf("/workspace/%d.png", i), MediaType: "image/png", Width: 4, Height: 3, Data: []byte{1}}
	}
	h := []Message{User("look"), {Role: RoleAssistant, ToolCalls: []ToolCall{{ID: "c", Name: "view", Input: "{}"}}}, {Role: RoleTool, ToolCallID: "c", Content: "[viewed]", Images: imgs}}
	v := view(h, true)
	images, lines := shown(v)
	if images != len(imgs)-imagesStep || len(lines) != imagesStep || !strings.HasSuffix(lines[0], msgImageTooMany+"]") {
		t.Errorf("%d shown, lines %q", images, lines)
	}
	if v[2].Images[0].Path != fmt.Sprintf("/workspace/%d.png", imagesStep) {
		t.Errorf("the first image shown is %s", v[2].Images[0].Path)
	}
	if h[2].Images[0].Path != "/workspace/0.png" || len(h[2].Images) != len(imgs) {
		t.Error("the view changed the stored history")
	}
}

// F-CTX-02 A3.
func TestImageLineWithoutPath(t *testing.T) {
	got := withoutImages("hi", []Image{{Width: 4, Height: 3}}, msgNoVision)
	if want := "hi\n[an image, 4x3: " + msgNoVision + "]"; got != want {
		t.Errorf("got %q, want %q", got, want)
	}
}
