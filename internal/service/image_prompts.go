package service

import (
	"errors"
	"fmt"
	"strings"
)

// Only an explicit count authorizes a batch. A list never expands a reservation.
func (r ImageRequest) ValidatePrompts() error {
	if r.Count < 1 || r.Count > 10 {
		return errors.New("n must be between 1 and 10")
	}
	if r.Prompts == nil {
		if strings.TrimSpace(r.Prompt) == "" {
			return errors.New("prompt is required")
		}
		return nil
	}
	if len(r.Prompts) != r.Count {
		return errors.New("逐张描述的数量必须与生成张数 n 一致")
	}
	for _, p := range r.Prompts {
		if strings.TrimSpace(p) == "" {
			return errors.New("每张图片都需要填写描述")
		}
	}
	return nil
}

func (r ImageRequest) PromptFor(index int) string {
	if r.Prompts == nil {
		return r.Prompt
	}
	return strings.TrimSpace(strings.TrimSpace(r.Prompt) + "\n" + strings.TrimSpace(r.Prompts[index]))
}

func (r ImageRequest) DisplayPrompt() string {
	if r.Prompts == nil {
		return r.Prompt
	}
	var b strings.Builder
	b.WriteString(r.Prompt)
	for i, p := range r.Prompts {
		fmt.Fprintf(&b, "\n第%d张：%s", i+1, p)
	}
	return strings.TrimSpace(b.String())
}
