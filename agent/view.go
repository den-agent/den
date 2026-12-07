package agent

// The view is the form of the stored history that the model sees on one
// call: F-CTX-02. It only adds to what the model saw before (R-CTX-03).

import "slices"

// view returns the messages of one request: F-CTX-02.
func view(history []Message, vision bool) []Message {
	history, _ = live(history) // 1.
	out := make([]Message, len(history))
	copy(out, history)
	// 3.
	start := -1 // the user message that started the loop in progress
	for i, o := range slices.Backward(out) {
		// A2: one right after tool results goes on the loop.
		if o.Role == RoleUser && (i == 0 || out[i-1].Role != RoleTool) {
			start = i
			break
		}
	}
	drop, lastReply := 0, -1
	if vision {
		drop = droppedImages(out)
	}
	for i, m := range out {
		if m.Role == RoleAssistant {
			lastReply = i
		}
	}
	for i := range out {
		m := &out[i]
		switch {
		case m.Role == RoleUser && (m.Context != "" || len(m.Memory) > 0 || len(m.Skills) > 0):
			// 2. · R-CTX-04
			if len(m.Skills) > 0 {
				m.Content = withSkills(m.Skills, m.Content)
			}
			if m.Context != "" {
				m.Content = withContext(m.Context, m.Content)
			}
			if len(m.Memory) > 0 {
				// F-MEM-01 3.
				m.Content = withMemory(m.Memory, m.Content)
			}
			m.Context, m.Memory, m.Skills = "", nil, nil
		case m.Role == RoleAssistant && i < start:
			m.Reasoning = ""
		default:
			// 5.
		}
		switch {
		case len(m.Images) > 0 && !vision:
			// A3 · R-CTX-06
			m.Content = withoutImages(m.Content, m.Images, msgNoVision)
			m.Images = nil
		case len(m.Images) > 0 && drop > 0:
			// A4 · R-CTX-05: an image before the last reply was shown.
			why := msgImageDropped
			if i > lastReply {
				why = msgImageTooMany
			}
			n := min(drop, len(m.Images))
			m.Content = withoutImages(m.Content, m.Images[:n], why)
			m.Images = m.Images[n:]
			drop -= n
		default: // 4.
		}
	}
	return out
}

// The most images a request carries, and the most bytes of them, and how
// far below each the oldest are cut once past it (R-CTX-05).
const (
	maxImages      = 40
	imagesStep     = 20
	maxImageBytes  = 12 << 20
	imageBytesStep = 6 << 20
)

// droppedImages is how many of the history's images, oldest first, a
// request leaves out. It depends on the history alone, so every call of a
// turn and every later turn cuts in the same place until the next step.
func droppedImages(history []Message) int {
	var sizes []int
	total := 0
	for _, m := range history {
		for _, img := range m.Images {
			sizes = append(sizes, len(img.Data))
			total += len(img.Data)
		}
	}
	drop := min(stepsOver(len(sizes), maxImages, imagesStep), len(sizes))
	need, n := stepsOver(total, maxImageBytes, imageBytesStep), 0
	for left := need; n < len(sizes) && left > 0; n++ {
		left -= sizes[n]
	}
	return max(drop, n)
}

// stepsOver is how much of n to leave out so that more than limit-step and
// at most limit remain: 0 up to limit, then step, 2*step, ... as n grows.
func stepsOver(n, limit, step int) int {
	if n <= limit {
		return 0
	}
	return ((n-limit-1)/step + 1) * step
}
