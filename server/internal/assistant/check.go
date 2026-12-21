package assistant

import (
	"context"
	"fmt"
	"io"

	"github.com/anthropics/anthropic-sdk-go/v2"
)

// Check makes one tiny API call (a few hundred tokens, well under a cent) to prove the key and the
// model work. It needs no database.
func (s *Service) Check(ctx context.Context, w io.Writer) bool {
	if !s.Enabled() {
		fmt.Fprintln(w, "assistant: off (FARMEXC_ANTHROPIC_KEY not set)")
		return false
	}
	resp, err := s.client.Messages.New(ctx, anthropic.MessageNewParams{
		Model:        anthropic.Model(s.Cfg.Model),
		MaxTokens:    256,
		OutputConfig: anthropic.OutputConfigParam{Effort: anthropic.OutputConfigEffortLow},
		Messages:     []anthropic.MessageParam{anthropic.NewUserMessage(anthropic.NewTextBlock("Reply with the single word OK."))},
	})
	if err != nil {
		fmt.Fprintf(w, "assistant: FAILED with model %s: %v\n", s.Cfg.Model, err)
		return false
	}
	u := Usage{Calls: 1, InputTokens: resp.Usage.InputTokens, OutputTokens: resp.Usage.OutputTokens}
	fmt.Fprintf(w, "assistant: OK, model %s answered (%d tokens in, %d out, $%.5f). Daily cap $%.2f, %d questions per farmer per day.\n",
		s.Cfg.Model, u.InputTokens, u.OutputTokens, float64(u.CostNanoUSD(s.Cfg.Model))/1e9,
		float64(s.Cfg.DailyNanoUSD)/1e9, s.Cfg.PerFarmerDay)
	return true
}
