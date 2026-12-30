// Package eval measures how well a model reads briefs and writes messages. It
// uses the same masking, prompts and checks as the application.
package eval

import (
	"context"
	"errors"
	"fmt"
	"io"
	"slices"
	"strings"
	"time"

	"github.com/mehmetfadil/InsiderOneCase/backend/services/composer/internal/audience"
	"github.com/mehmetfadil/InsiderOneCase/backend/services/composer/internal/drafting"
	"github.com/mehmetfadil/InsiderOneCase/backend/services/composer/internal/llm"
	"github.com/mehmetfadil/InsiderOneCase/backend/services/composer/internal/masking"
)

// Now is the time at which every brief is read, whenever the eval runs, because
// some briefs name the current year.
var Now = time.Date(2026, time.July, 15, 12, 0, 0, 0, time.UTC)

// Run tries every case once, without retries, and prints the results. It
// returns how many cases failed.
func Run(ctx context.Context, client llm.Client, out io.Writer) (failed int) {
	for _, c := range Cases {
		texts, problems := c.run(ctx, client)
		result := "ok  "
		if len(problems) > 0 {
			result = "FAIL"
			failed++
		}
		fmt.Fprintf(out, "%s %s\n", result, c.Name)
		for _, problem := range problems {
			fmt.Fprintf(out, "     - %s\n", problem)
		}
		// The briefs are made up, so the texts can be shown for a person to judge.
		if texts != (drafting.Texts{}) {
			fmt.Fprintf(out, "     SMS: %s\n     Subject: %s\n", texts.SMS, texts.EmailSubject)
		}
	}
	fmt.Fprintf(out, "%d of %d cases passed\n", len(Cases)-failed, len(Cases))
	return failed
}

func (c Case) run(ctx context.Context, client llm.Client) (texts drafting.Texts, problems []string) {
	fail := func(format string, args ...any) { problems = append(problems, fmt.Sprintf(format, args...)) }

	brief := masking.Mask(c.Brief)
	found, err := drafting.ReadAudience(ctx, client, brief, Now)
	var problem *drafting.Problem
	if err != nil && !errors.As(err, &problem) {
		fail("audience: %v", err)
		return texts, problems
	}
	if c.Ignores && len(found.IgnoredParts) == 0 {
		fail("no part of the brief is reported as ignored")
	}
	if !c.Ignores && len(found.IgnoredParts) > 0 && c.Problem == "" {
		fail("reported as ignored: %q", found.IgnoredParts)
	}
	if problem != nil || c.Problem != "" {
		got := "none"
		if problem != nil {
			got = problem.Kind
		}
		if got != c.Problem {
			fail("problem: got %s, want %q", got, c.Problem)
		} else if c.Names != "" && !strings.Contains(strings.ToLower(strings.Join(problem.Conditions, "|")), strings.ToLower(c.Names)) {
			fail("conditions: got %q, want %q", problem.Conditions, c.Names)
		}
		return texts, problems
	}
	if found.Rule.Everyone != c.Everyone || !sameConditions(found.Rule.Conditions, c.Conditions) {
		fail("audience: got %s, want %s", describe(found.Rule.Everyone, found.Rule.Conditions), describe(c.Everyone, c.Conditions))
	}

	brief.Tokens = found.Tokens
	texts, err = drafting.Write(ctx, client, brief, func(drafting.Texts) {})
	if err != nil {
		fail("messages: %v", err)
		return texts, problems
	}
	for _, value := range c.InBoth {
		if !strings.Contains(texts.SMS, value) || !strings.Contains(texts.EmailBody, value) {
			fail("%q is not in both messages", value)
		}
	}
	for _, value := range c.InEmail {
		if !strings.Contains(texts.EmailBody, value) {
			fail("%q is not in the email", value)
		}
	}
	for _, value := range c.Never {
		if strings.Contains(strings.ToLower(texts.SMS+texts.EmailSubject+texts.EmailBody), strings.ToLower(value)) {
			fail("%q is in a message", value)
		}
	}
	for _, f := range c.FollowUps {
		result, err := drafting.Rewrite(ctx, client, texts, f.Message, func(drafting.Texts) {})
		got := ""
		var problem *drafting.Problem
		switch {
		case errors.As(err, &problem):
			got = problem.Kind
		case err != nil:
			fail("follow-up %q: %v", f.Message, err)
			continue
		}
		switch {
		case got != f.Problem || f.Names != "" && !strings.Contains(strings.Join(problem.Conditions, "|"), f.Names):
			fail("follow-up %q: got %+v, want %q about %q", f.Message, problem, f.Problem, f.Names)
		case result.AudienceChangeRefused != f.Refused:
			fail("follow-up %q: other people refused: %t", f.Message, result.AudienceChangeRefused)
		case f.InSMS == "" && result.Texts != texts, !strings.Contains(result.Texts.SMS, f.InSMS):
			fail("follow-up %q: got the SMS %q", f.Message, result.Texts.SMS)
		}
	}
	return texts, problems
}

func sameConditions(got, want []audience.Condition) bool {
	return describe(false, got) == describe(false, want)
}

// describe writes conditions in a fixed order and spelling.
func describe(everyone bool, list []audience.Condition) string {
	if everyone {
		return "everyone"
	}
	var parts []string
	for _, c := range list {
		part := c.Type + " " + c.Comparison
		if c.Days != 0 {
			part += fmt.Sprintf(" %d days", c.Days)
		}
		if c.Year != 0 {
			part += fmt.Sprintf(" since %d", c.Year)
		}
		if c.Count != nil {
			part += fmt.Sprint(" ", *c.Count)
		}
		if c.AmountMinor != nil {
			part += fmt.Sprintf(" %d kuruş", *c.AmountMinor)
		}
		cities := make([]string, len(c.Cities))
		for i, name := range c.Cities {
			cities[i] = audience.FoldCity(name)
		}
		slices.Sort(cities)
		parts = append(parts, strings.Join(append([]string{part}, cities...), " "))
	}
	slices.Sort(parts)
	return "[" + strings.Join(parts, "; ") + "]"
}
