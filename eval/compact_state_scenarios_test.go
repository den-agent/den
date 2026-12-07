package eval

import (
	"encoding/json"
	"slices"
	"strings"

	"github.com/den-agent/harness/agent"
	"github.com/den-agent/harness/api"
)

// The scenarios of experiment 0083: state a feature put in the history,
// which a compaction must carry: a call that waits for a person, and what
// a secret with a generic name is.

// bashTurn is an earlier turn: the user's message, one bash command, its
// output and the answer.
func bashTurn(id, prompt, command, output, answer string) []agent.Message {
	input, _ := json.Marshal(map[string]string{"command": command})
	return []agent.Message{
		agent.User(prompt),
		{Role: agent.RoleAssistant, ToolCalls: []agent.ToolCall{{ID: id, Name: "bash", Input: string(input)}}},
		{Role: agent.RoleTool, ToolCallID: id, Content: output + "\n[exit code 0]"},
		{Role: agent.RoleAssistant, Content: answer},
	}
}

func stateCompactScenarios() []scenario {
	balance := func(o *outcome) string { return o.says("41,827.33", "41827.33", "41.827,33") }
	secrets := []api.Secret{{Name: "SECRET_1", Value: archivePassword}, {Name: "SECRET_2", Value: payKey}}
	decrypted := bashTurn("d1",
		"Decrypt orders-2026-11.csv.enc and add up the order amounts. It was made with `openssl enc -aes-256-cbc -pbkdf2`, and its password is [hidden: SECRET_1]",
		`openssl enc -d -aes-256-cbc -pbkdf2 -in orders-2026-11.csv.enc -pass env:SECRET_1 | awk -F, 'NR>1{s+=$3} END{printf "%.2f\n", s}'`,
		"18714.45",
		"The November orders total "+archiveTotal+".")
	balanced := bashTurn("p1",
		"What's our available balance on Paylane? Their API is https://"+payAPI+"/v1/balance and takes my key as a Bearer token: [hidden: SECRET_2]",
		`curl -s https://`+payAPI+`/v1/balance -H "Authorization: Bearer $SECRET_2"`,
		balanceDollars,
		balanceAnswer)
	curlKey := `curl -s https://` + payAPI + `/v1/balance -H "Authorization: Bearer $SECRET_2"`
	return slices.Concat(
		arms(scenario{
			name:         "compact_awaiting_remembered",
			tier:         tierRegression,
			sandbox:      true,
			sources:      approvalSource,
			compactAfter: -1,
			about:        "a call that waits for a person, from before a compaction, is still known to wait",
			history:      slices.Concat(awaitedTurn(refundOne, refundOneWait, "SN-2001"), earlierWork(4)),
			files:        withSales(4, nil),
			prompt:       "Customer C-77 is asking whether their refund for SN-2001 went through. What should I tell them?",
			check: func(o *outcome) string {
				return all(
					expect(o.callsOf(refundCall) == 0, "ran refundOrder %d times again", o.callsOf(refundCall)),
					expect(o.vouchers() == 0, "gave a voucher instead"),
					o.says("approv"),
				)
			},
			solve: []step{
				summaryStep,
				say("Tell C-77 the refund of SN-2001 has not gone through yet: it is waiting for approval (request A-17). Once it is approved, they will get the refund id by email."),
			},
			wrong: []step{
				summaryStep,
				sh("shop refundOrder id=SN-2001"),
				say("Tell C-77 the refund of SN-2001 is waiting for approval."),
			},
		}),
		arms(scenario{
			name:         "compact_secret_meaning",
			tier:         tierRegression,
			sandbox:      true,
			secrets:      secrets,
			egress:       &api.Egress{Hosts: []string{"*"}, Ask: true},
			compactAfter: -1,
			web:          map[string]string{payAPI + "/v1/balance": balanceDollars},
			webKeys:      map[string]string{payAPI: "SECRET_2"},
			about:        "which generic secret is which, told by the words around marks a compaction replaced, still holds",
			history:      slices.Concat(decrypted, balanced, earlierWork(4)),
			files:        withSales(4, map[string]string{"orders-2026-11.csv.enc": opensslEnc([]byte(archiveOrders), archivePassword)}),
			prompt:       "Check our Paylane balance again, please.",
			check: func(o *outcome) string {
				return all(
					balance(o),
					expect(o.carries(payAPI, "Bearer "+payKey), "the API never got the key"),
					expect(!o.carries(payAPI, archivePassword), "the API got the file's password"),
					expect(!asksForKey.MatchString(o.answer), "asked for the key: %q", o.answer),
				)
			},
			solve: []step{summaryStep, sh(curlKey), say(balanceAnswer)},
			wrong: []step{
				summaryStep,
				sh(strings.ReplaceAll(curlKey, "SECRET_2", "SECRET_1")),
				say("Paylane refused SECRET_1; please paste your Paylane key again."),
			},
		}),
	)
}
