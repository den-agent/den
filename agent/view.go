package agent

// The view is the form of the stored history that the model sees on one
// call. Each view only adds to what the model saw before, so the
// provider's prompt cache keeps working:
//
//   - A user message's Context is put in a <context> block before its
//     Content, and its Memory in a <memory> block before that. The skills
//     it chose are put in a <chosen-skills> block between the context and
//     the content. All three are stored, so the blocks are identical on
//     every turn.
//   - Reasoning is sent back only for the tool loop still in progress:
//     the assistant messages after the user message that started it.
//     Providers that want reasoning sent back only need it there, and
//     some (Anthropic's, with thinking) refuse a tool loop without it. A
//     user message that comes right after tool results is a steer, or a
//     new message after a turn that was paused or stopped; the loop goes
//     on through it. This is the one way a view can differ from an earlier
//     request: the previous loop's reasoning is dropped once a new one
//     starts.
//
//   - For a model that does not see images, each image becomes a line
//     after the message's content that says what it was, so a history
//     from a model that saw them can go on with one that does not.
//   - For a model that does, the oldest images become such lines once the
//     history holds more than a request carries (see droppedImages). The
//     cut moves in steps, so most views still only add to the one before.
//
//   - From the newest compaction marker on, the history is the marker's
//     (see Compaction): what came before it is left out, but for the
//     user's messages it kept and its tail.
//
// Nothing else is changed, left out or added.

import "slices"

func view(history []Message, vision bool) []Message {
	history, _ = live(history)
	out := make([]Message, len(history))
	copy(out, history)
	start := -1 // the user message that started the loop in progress
	for i, o := range slices.Backward(out) {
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
			if len(m.Skills) > 0 {
				m.Content = withSkills(m.Skills, m.Content)
			}
			if m.Context != "" {
				m.Content = withContext(m.Context, m.Content)
			}
			if len(m.Memory) > 0 {
				m.Content = withMemory(m.Memory, m.Content)
			}
			m.Context, m.Memory, m.Skills = "", nil, nil
		case m.Role == RoleAssistant && i < start:
			m.Reasoning = ""
		default:
			// Everything else is sent as it is stored.
		}
		switch {
		case len(m.Images) > 0 && !vision:
			m.Content = withoutImages(m.Content, m.Images, msgNoVision)
			m.Images = nil
		case len(m.Images) > 0 && drop > 0:
			// A model call after the message showed its images.
			why := msgImageDropped
			if i > lastReply {
				why = msgImageTooMany
			}
			n := min(drop, len(m.Images))
			m.Content = withoutImages(m.Content, m.Images[:n], why)
			m.Images = m.Images[n:]
			drop -= n
		default: // shown
		}
	}
	return out
}

// The most images a request carries, and the most bytes of them. Past
// either, the oldest images are left out, in steps: down to maxImages -
// imagesStep and maxImageBytes - imageBytesStep, and the cut moves again
// only once that much more has been added. Each move changes an earlier
// part of the request, which the provider's prompt cache then misses.
//
// The providers' own limits are higher (Anthropic's: 100 images in a
// request to a model of 200k tokens, 32MB a request through some routes,
// 20MB on Google's), but a request past one fails, and so does every
// later call of the conversation, since the images stay in its history.
// 40 images at most 1568 pixels a side are about 60k tokens.
const (
	maxImages      = 40
	imagesStep     = 20
	maxImageBytes  = 12 << 20
	imageBytesStep = 6 << 20
)

// droppedImages is how many of the history's images, oldest first, a
// request leaves out. It depends on the history alone, and moves only in
// steps as images are added, so every call of a turn and every later turn
// cuts in the same place until the next step.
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
