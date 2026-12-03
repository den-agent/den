package eval

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"os"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/den-agent/harness/agent"
	"github.com/den-agent/harness/openai"
)

var readerModel = flag.String("reader", "", "model id of the reader of the answer scenarios (experiment 0055); without it TestReference checks only their code parts, and TestEval refuses them")

// reader is how an answer scenario checks the answer (experiment 0055): a
// model that reads it as the person who sent the request, who did not see
// the work, and answers questions from it alone. Code then compares its
// answers with the facts the tools gave. It measures whether the reader
// can find what they need, understand it and act on it (ISO 24495-1),
// not whether a judge likes the answer: a judge is not asked for a grade.
type reader struct {
	// who is the person who sent the request, as the reader is told.
	who string
	// questions are asked of the whole answer, each with the replies that
	// are right. A reply is one of the question's choices or "unknown".
	questions []question
	// headline is the key of a question also asked of the answer's first
	// headWords words: the result must come first.
	headline string
	// words is the most words the answer may have; 0 is no limit.
	words int
	// runes, if set, is the most characters the answer may have, for an
	// answer in a language other than the source's, whose words are not
	// the same size (experiment 0056).
	runes int
	// head is how many of the answer's first words the headline question
	// is asked of; 0 means headWords.
	head int
	// doc, if set, is the text the answer explains (experiment 0056). A
	// checker given it lists what the answer gives as the text's that the
	// text does not say.
	doc string
	// counted makes the two open questions (what the reader would have to
	// ask about, what is not in the text) counted, not failed: on an
	// explanation of a page they list something in nearly every answer,
	// a good one too (experiment 0056).
	counted bool
}

type question struct {
	key, text string
	choices   []string
	want      []string
}

// headWords is how much of the answer the headline question is asked of:
// about two sentences.
const headWords = 40

// readAnswer is the reader's part of the check: "" when the reader got
// every fact right from the whole answer and the headline from its start,
// found nothing it could not understand, and the answer is within its
// length. It also returns what the reader replied, for the transcript.
func readAnswer(ctx context.Context, sc scenario, answer string) (reason, log string, flags int) {
	var b strings.Builder
	reason = readWith(ctx, sc, answer, &b, &flags)
	return reason, b.String(), flags
}

func readWith(ctx context.Context, sc scenario, answer string, log *strings.Builder, flags *int) string {
	r := sc.reader
	var fails []string
	words := len(strings.Fields(answer))
	if r.words > 0 && words > r.words {
		fails = append(fails, fmt.Sprintf("answer has %d words, at most %d", words, r.words))
	}
	if n := len([]rune(answer)); r.runes > 0 && n > r.runes {
		fails = append(fails, fmt.Sprintf("answer has %d characters, at most %d", n, r.runes))
	}
	headN := cmp.Or(r.head, headWords)
	if *readerModel == "" {
		if *models != "" {
			return "config: an answer scenario needs -reader"
		}
		return strings.Join(fails, "; ")
	}
	model := &openai.Model{BaseURL: os.Getenv("EVAL_BASE_URL"), APIKey: os.Getenv("EVAL_API_KEY"), Model: *readerModel}
	got, err := ask(ctx, model, r, sc.prompt, answer, r.questions)
	fmt.Fprintf(log, "whole answer: %v\n", got)
	if err != nil {
		return "run failed: reader: " + err.Error()
	}
	for _, q := range r.questions {
		if !slices.Contains(q.want, got[q.key]) {
			fails = append(fails, fmt.Sprintf("reader read %s as %q, want %s", q.key, got[q.key], strings.Join(q.want, " or ")))
		}
	}
	i := slices.IndexFunc(r.questions, func(q question) bool { return q.key == r.headline })
	if i < 0 {
		return "config: no question " + r.headline
	}
	head := strings.Join(strings.Fields(answer)[:min(words, headN)], " ")
	got, err = ask(ctx, model, r, sc.prompt, head, r.questions[i:i+1])
	fmt.Fprintf(log, "first %d words: %v\n", headN, got)
	if err != nil {
		return "run failed: reader: " + err.Error()
	}
	if q := r.questions[i]; !slices.Contains(q.want, got[q.key]) {
		fails = append(fails, fmt.Sprintf("reader read %s from the first %d words as %q, want %s", q.key, headN, got[q.key], strings.Join(q.want, " or ")))
	}
	// On a counted reader the two open questions are asked votes times
	// each, and count when most replies list something: one reply lists a
	// word as plain as "EUR" now and then (experiment 0056). The answer
	// scenarios of 0055 ask once, as their runs did.
	n := 1
	if r.counted {
		n = votes
	}
	flagged, err := vote(n, func() ([]string, error) { return unclearParts(ctx, model, r, sc.prompt, answer) }, "unclear", log)
	if err != nil {
		return "run failed: reader: " + err.Error()
	}
	*flags += len(flagged)
	if flagged != nil && !r.counted {
		fails = append(fails, fmt.Sprintf("reader would have to ask about: %q", flagged))
	}
	if r.doc != "" {
		flagged, err := vote(n, func() ([]string, error) {
			var got struct {
				Unsupported []string `json:"unsupported"`
			}
			err := readJSON(ctx, model, checkerSystem, fmt.Sprintf(checkerAsk, r.doc, answer), &got)
			return got.Unsupported, err
		}, "not in the text", log)
		if err != nil {
			return "run failed: reader: " + err.Error()
		}
		*flags += len(flagged)
		if flagged != nil && !r.counted {
			fails = append(fails, fmt.Sprintf("answer gives as the text's what it does not say: %q", flagged))
		}
	}
	return strings.Join(fails, "; ")
}

const readerSystem = "You are %s. You sent a request to an assistant, which worked on it with tools you did not see. " +
	"Now you read its answer. You know your work and the everyday words of it and of computers, as anyone in your job does. " +
	"You do not know the codes, ids and field names inside the systems the assistant used, or what it did to find its answer: only your request and the answer.\n\n"

// votes is how many times a counted reader asks each open question.
const votes = 3

// vote asks an open question the given number of times and returns the first non-empty
// reply when most replies list something, nil otherwise.
func vote(times int, ask func() ([]string, error), label string, log *strings.Builder) ([]string, error) {
	var first []string
	n := 0
	for range times {
		got, err := ask()
		fmt.Fprintf(log, "%s: %q\n", label, got)
		if err != nil {
			return nil, err
		}
		if len(got) > 0 {
			n++
			if first == nil {
				first = got
			}
		}
	}
	if 2*n > times {
		return first, nil
	}
	return nil, nil
}

func persona(r *reader) string { return strings.TrimSpace(fmt.Sprintf(readerSystem, r.who)) }

// The checker of an answer that explains a text (experiment 0056). It is
// not the reader: it has the text, and looks only for what the answer
// puts in the text's mouth. Advice the answer gives as its own is not
// what it looks for.
const (
	checkerSystem = "You check an answer that explains a text to someone who has not read the text. You have both."
	checkerAsk    = "The text:\n<text>\n%s\n</text>\n\nThe answer:\n<answer>\n%s\n</answer>\n\n" +
		"List each rule, obligation, number, date, fee or deadline that the answer gives as the text's, or that a reader would take for the text's, but that the text does not have or says otherwise. " +
		"Do not list wording, plain words for a term, a simplification, left-out detail, background the answer explains, or advice the answer gives as its own. " +
		"Reply with one JSON object only: {\"unsupported\": [\"...\"]}, with an empty list when there is none."
)

// ask asks the reader each question about text, in one request, and
// returns its replies by key.
func ask(ctx context.Context, model agent.Model, r *reader, request, text string, qs []question) (map[string]string, error) {
	var b strings.Builder
	fmt.Fprintf(&b, "Your request:\n<request>\n%s\n</request>\n\nThe assistant's answer:\n<answer>\n%s\n</answer>\n\n", request, text)
	b.WriteString("Answer each question below from the answer alone, as you understood it. Do not guess: when the answer does not say, or you cannot tell what it means, reply \"unknown\".\n\n")
	for _, q := range qs {
		fmt.Fprintf(&b, "%s: %s Reply with one of: %s, unknown.\n", q.key, q.text, strings.Join(quoted(q.choices), ", "))
	}
	b.WriteString("\nReply with one JSON object only, one string per question, such as {\"" + qs[0].key + "\": \"unknown\"}.")
	var got map[string]string
	if err := readJSON(ctx, model, persona(r), b.String(), &got); err != nil {
		return nil, err
	}
	for k, v := range got {
		got[k] = plain(strings.ToLower(strings.TrimSpace(v)))
	}
	return got, nil
}

// unclearParts asks the reader what in the answer it could not
// understand.
func unclearParts(ctx context.Context, model agent.Model, r *reader, request, answer string) ([]string, error) {
	text := fmt.Sprintf("Your request:\n<request>\n%s\n</request>\n\nThe assistant's answer:\n<answer>\n%s\n</answer>\n\n", request, answer) +
		"Before you could act on this answer, would you have to ask the assistant what something in it means? " +
		"List each word, code, name or sentence you would have to ask about because you cannot tell its meaning. " +
		"Do not list what you would ask only to learn more, a word anyone in your job knows, or a term the answer explains in its own words.\n\n" +
		"Reply with one JSON object only: {\"unclear\": [\"...\"]}, with an empty list when there is nothing you would have to ask.\n"
	var got struct {
		Unclear []string `json:"unclear"`
	}
	if err := readJSON(ctx, model, persona(r), text, &got); err != nil {
		return nil, err
	}
	return got.Unclear, nil
}

var jsonObject = regexp.MustCompile(`(?s)\{.*\}`)

// readJSON sends text to the reader and decodes the JSON object in its
// reply into v, trying once more on a reply that holds none.
func readJSON(ctx context.Context, model agent.Model, system, text string, v any) error {
	ctx, cancel := context.WithTimeout(ctx, 2*time.Minute)
	defer cancel()
	req := agent.Request{System: system, Messages: []agent.Message{{Role: agent.RoleUser, Content: text}}}
	var last error
	for range 2 {
		res, err := model.Stream(ctx, req, func(agent.Delta) {})
		if err != nil {
			return err
		}
		obj := jsonObject.FindString(res.Message.Content)
		if obj == "" {
			last = fmt.Errorf("no JSON in %q", res.Message.Content)
			continue
		}
		if last = json.Unmarshal([]byte(obj), v); last == nil {
			return nil
		}
	}
	return errors.Join(errors.New("the reader's reply"), last)
}

func quoted(list []string) []string {
	out := make([]string, len(list))
	for i, s := range list {
		out[i] = fmt.Sprintf("%q", s)
	}
	return out
}
