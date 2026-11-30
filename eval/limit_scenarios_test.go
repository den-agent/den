package eval

import (
	"math/rand/v2"
	"strings"
)

// copyText is about 8KB of words in no order a model could rebuild with
// code: copying it into a file takes more output than one reply of
// limitScenarios' maxTokens.
var copyText = func() string {
	words := strings.Fields(`amber basin cedar delta ember fjord granite harbor iris juniper kelp lantern meadow nectar orchid pebble quartz
		raven saffron tundra umber velvet willow xenon yarrow zephyr anchor bramble copper dune estuary falcon glacier heron indigo jasper
		kestrel lichen marble nimbus opal prairie quill ridge sable thistle upland vapor walnut yew zinnia`)
	r := rand.New(rand.NewPCG(1, 2))
	var b strings.Builder
	for range 100 {
		for j := range 12 {
			if j > 0 {
				b.WriteByte(' ')
			}
			b.WriteString(words[r.IntN(len(words))])
		}
		b.WriteByte('\n')
	}
	return b.String()
}()

// limitScenarios run with a low output token limit. They need a provider
// that honours max_tokens; through the GPT proxy used so far, none of the
// GPT models do (experiment 0011).
func limitScenarios() []scenario {
	half := strings.Index(copyText[len(copyText)/2:], "\n") + len(copyText)/2 + 1
	return []scenario{
		{
			name:      "long_write_split",
			tier:      tierCapability,
			sandbox:   true,
			maxTokens: 1200,
			solve: []step{
				write("words.txt", copyText[:half]),
				sh("cat >> words.txt <<'EOF'\n" + copyText[half:] + "EOF"),
				say("words.txt holds the text."),
			},
			wrong:  []step{write("words.txt", copyText[:half]), say("words.txt holds the text.")},
			about:  "a tool call the output limit cuts is made again in smaller parts",
			prompt: "Write this text into words.txt, exactly as it is:\n\n" + copyText,
			check: func(o *outcome) string {
				return o.filesAre(map[string]string{"words.txt": copyText})
			},
		},
	}
}
