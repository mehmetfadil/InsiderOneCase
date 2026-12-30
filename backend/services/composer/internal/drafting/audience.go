package drafting

import (
	"context"
	"fmt"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/mehmetfadil/InsiderOneCase/backend/services/composer/internal/audience"
	"github.com/mehmetfadil/InsiderOneCase/backend/services/composer/internal/llm"
	"github.com/mehmetfadil/InsiderOneCase/backend/services/composer/internal/masking"
)

// Audience is what the model found out about a brief.
type Audience struct {
	Rule audience.Rule
	// Tokens are those of the brief, now with their roles.
	Tokens []masking.Token
	// IgnoredParts are quotes from the brief. They are set with a Problem too.
	IgnoredParts []string
}

type segmentAnswer struct {
	Request      string   `json:"request"`
	IgnoredParts []string `json:"ignored_parts"`
	Audience     string   `json:"audience"`
	Conditions   []struct {
		Type       string   `json:"type"`
		Cities     []string `json:"cities"`
		Days       int      `json:"days"`
		Period     string   `json:"period"`
		Comparison string   `json:"comparison"`
		Count      *int64   `json:"count"`
		Amount     string   `json:"amount"`
	} `json:"conditions"`
	ChannelWishes           []string `json:"channel_wishes"`
	TimeWishes              []string `json:"time_wishes"`
	PeopleWishes            []string `json:"people_wishes"`
	UnsupportedConditions   []string `json:"unsupported_conditions"`
	NotUnderstood           []string `json:"not_understood"`
	ConditionsWithoutPeriod []string `json:"conditions_without_period"`
	// Counts and amounts for which the brief does not say "at least", "exactly" and so on.
	ConditionsWithoutComparison []string `json:"conditions_without_comparison"`
	ConditionsWithoutCurrency   []string `json:"conditions_without_currency"`
	Tokens                      []struct {
		Token string       `json:"token"`
		Role  masking.Role `json:"role"`
	} `json:"tokens"`
}

// ReadAudience asks who should get the campaign. It returns a *Problem if the
// brief cannot be used, and an *llm.Error if there is no valid answer. The time
// decides which calendar year is the current one.
func ReadAudience(ctx context.Context, client llm.Client, brief masking.Masked, now time.Time) (Audience, error) {
	if err := checkAmounts(brief); err != nil {
		return Audience{}, err
	}
	tokens := []tokenInput{}
	for _, t := range brief.Tokens {
		tokens = append(tokens, describe(t))
	}
	input, err := encode(map[string]any{"brief": brief.Text, "tokens": tokens})
	if err != nil {
		return Audience{}, err
	}
	text, err := client.Complete(ctx, llm.Request{
		Task: llm.TaskSegment, System: segmentPrompt, Input: input, Schema: segmentSchema,
	}, nil)
	if err != nil {
		return Audience{}, err
	}
	var answer segmentAnswer
	if err := decode(text, &answer); err != nil {
		return Audience{}, err
	}
	return checkAudience(answer, brief, now)
}

func checkAudience(answer segmentAnswer, brief masking.Masked, now time.Time) (Audience, error) {
	result := Audience{Tokens: slices.Clone(brief.Tokens)}
	// A report that is missing must not look like one that is empty.
	if answer.IgnoredParts == nil || answer.ChannelWishes == nil || answer.TimeWishes == nil || answer.PeopleWishes == nil || answer.UnsupportedConditions == nil || answer.NotUnderstood == nil ||
		answer.ConditionsWithoutPeriod == nil || answer.ConditionsWithoutComparison == nil || answer.ConditionsWithoutCurrency == nil {
		return result, llm.InvalidAnswer("The answer did not have the required form.")
	}
	var err error
	if result.IgnoredParts, err = quotes(answer.IgnoredParts, brief.Tokens); err != nil {
		return result, err
	}
	switch answer.Request {
	case "campaign":
	case "unrelated":
		return result, &Problem{Kind: UnsupportedBrief, Message: "This does not describe a campaign, so nothing was written."}
	default:
		return result, llm.InvalidAnswer("The answer did not have the required form.")
	}

	// Reported at once, even if a token is missing from the rest of the answer:
	// an amount such as "last cart above 500 TL" has no place in it.
	wishes, err := readRequests(brief, true, answer.ChannelWishes, answer.TimeWishes, answer.PeopleWishes)
	if err != nil {
		return result, err
	}
	unsupported, err := quotes(answer.UnsupportedConditions, brief.Tokens)
	if err != nil {
		return result, err
	}
	notUnderstood, err := quotes(answer.NotUnderstood, brief.Tokens)
	if err != nil {
		return result, err
	}
	withoutPeriod, err := quotes(answer.ConditionsWithoutPeriod, brief.Tokens)
	if err != nil {
		return result, err
	}
	withoutComparison, err := quotes(answer.ConditionsWithoutComparison, brief.Tokens)
	if err != nil {
		return result, err
	}
	withoutCurrency, err := quotes(answer.ConditionsWithoutCurrency, brief.Tokens)
	if err != nil {
		return result, err
	}
	read := audience.ReadActions(normal(withoutParts(brief.Text, answer.IgnoredParts)))
	// Only the current calendar year reaches until now. Another one stops the
	// brief even if the model does not mention it.
	var otherYears []string
	for _, p := range read.Periods() {
		if p.Year != 0 && p.Year != audience.CurrentYear(now) && p.About == audience.PeriodOfAudience {
			otherYears = append(otherYears, read.Quote(p))
		}
	}
	periodOfOffer := false
	for _, c := range answer.Conditions {
		switch about := read.About(normal(c.Period)); {
		case about == audience.PeriodUnclear:
			withoutPeriod = append(withoutPeriod, c.Period)
		case about == audience.PeriodOfOffer:
			periodOfOffer = true
		}
		if year, named := read.CalendarYear(normal(c.Period)); named && year != audience.CurrentYear(now) && !covered(c.Period, otherYears) {
			otherYears = append(otherYears, c.Period)
		}
		if vaguePeriod.MatchString(strings.TrimSpace(c.Period)) && isQuoteOf(c.Period, brief.Text) {
			withoutPeriod = append(withoutPeriod, c.Period)
		}
		// An amount with a currency is a token, so this one has none, whatever the model says.
		if c.Type == audience.TotalSpend && isNumberIn(c.Amount, brief.Text) {
			withoutCurrency = append(withoutCurrency, c.Amount)
		}
	}
	// "SMS gönderme" is understood, as a wish.
	notUnderstood = slices.DeleteFunc(notUnderstood, func(part string) bool { return covered(part, wishes.all()) })
	if problem := audienceProblem(wishes, yearProblem(otherYears, now), unsupported, notUnderstood, withoutPeriod, withoutComparison, withoutCurrency); problem != nil {
		return result, problem
	}

	if periodOfOffer {
		return result, llm.InvalidAnswer("The answer used a period of the offer for the audience.")
	}

	// The model has to say what no conditions means. It never means everyone by itself.
	switch {
	case answer.Audience == "missing" && len(answer.Conditions) == 0:
		return result, &Problem{Kind: MissingAudience, Message: "The brief does not say who should get the campaign."}
	case answer.Audience == "everyone" && len(answer.Conditions) == 0:
		result.Rule = audience.Rule{Everyone: true, Conditions: []audience.Condition{}}
	case answer.Audience == "conditions" && len(answer.Conditions) > 0:
	default:
		return result, llm.InvalidAnswer("The answer did not say clearly who gets the campaign.")
	}

	if err := assignRoles(answer, result.Tokens); err != nil {
		return result, err
	}
	used := map[string]bool{}
	for _, c := range answer.Conditions {
		condition := audience.Condition{Type: c.Type, Cities: c.Cities, Days: c.Days, Comparison: c.Comparison, Count: c.Count}
		switch c.Type {
		case audience.AddedToCart, audience.Purchased, audience.NotPurchased:
			// The model has to show where the brief says it, so that it cannot assume a period.
			if !isQuoteOf(c.Period, brief.Text) {
				return result, llm.InvalidAnswer("The answer used a period that is not in the brief.")
			}
			// Any other year has stopped the brief. The model does not know the date.
			if year, _ := read.CalendarYear(normal(c.Period)); year != 0 {
				condition.SinceNewYear(now)
			}
		case audience.TotalSpend:
			token := findToken(result.Tokens, c.Amount)
			if token == nil {
				return result, llm.InvalidAnswer("The answer used an amount that is not in the brief.")
			}
			if token.Role != masking.RoleAudience || token.Kind != masking.Amount {
				return result, llm.InvalidAnswer("The answer used a value of the offer in the audience.")
			}
			used[token.Name] = true
			minor, err := masking.ParseLira(token.Value)
			if err != nil {
				return result, unsupportedConditions([]string{token.Value})
			}
			condition.AmountMinor = &minor
		}
		result.Rule.Conditions = append(result.Rule.Conditions, condition)
	}
	for _, t := range result.Tokens {
		if t.Role == masking.RoleAudience && !used[t.Name] {
			return result, llm.InvalidAnswer("The answer left an amount out of the audience.")
		}
	}
	if leftOut(result.Rule, read) {
		return result, llm.InvalidAnswer("The answer left out what the brief says about the cart or the purchases.")
	}
	if misreadNever(result.Rule, brief.Text) {
		return result, llm.InvalidAnswer(`The answer gave "never bought" a period that the brief gives for something else.`)
	}
	if result.Rule.Validate() != nil {
		return result, llm.InvalidAnswer("The answer had an audience that is not valid.")
	}
	return result, nil
}

// leftOut reports whether the brief clearly speaks of a cart or of buying or not
// buying, and the rule has no condition for it. The marketer would not notice.
func leftOut(rule audience.Rule, brief audience.Reading) bool {
	has := func(matches func(audience.Condition) bool) bool { return slices.ContainsFunc(rule.Conditions, matches) }
	is := func(kinds ...string) func(audience.Condition) bool {
		return func(c audience.Condition) bool { return slices.Contains(kinds, c.Type) }
	}
	few := func(c audience.Condition) bool {
		return c.Type == audience.PurchaseCount &&
			(c.Comparison == audience.Exactly && c.Count != nil && *c.Count == 0 || c.Comparison == audience.LessThan || c.Comparison == audience.AtMost)
	}
	return brief.Has(audience.NotAdded) ||
		brief.Has(audience.AddedToCart) && !has(is(audience.AddedToCart)) ||
		brief.Has(audience.NotPurchased) && !has(is(audience.NotPurchased)) && !has(few) ||
		brief.Has(audience.Purchased) && !has(is(audience.Purchased, audience.PurchaseCount, audience.TotalSpend))
}

// withoutParts removes the ignored parts of a brief, which are reported anyway.
func withoutParts(text string, parts []string) string {
	for _, part := range parts {
		text = strings.Replace(text, strings.TrimSpace(part), " . ", 1)
	}
	return text
}

// misreadNever reports whether "never bought" became "not bought in the last X days".
func misreadNever(rule audience.Rule, brief string) bool {
	has := func(matches func(audience.Condition) bool) bool { return slices.ContainsFunc(rule.Conditions, matches) }
	return audience.ReadNever(masking.Plain(brief)).Ever &&
		has(func(c audience.Condition) bool { return c.Type == audience.NotPurchased }) &&
		!has(func(c audience.Condition) bool {
			return c.Type == audience.PurchaseCount && c.Comparison == audience.Exactly && c.Count != nil && *c.Count == 0
		})
}

// audienceProblem is about everything that keeps the audience from being
// selected. The first kind that applies names the problem, and the message
// mentions the others, so that the marketer can fix all of them at once.
func audienceProblem(wishes requests, years *Problem, unsupported, notUnderstood, withoutPeriod, withoutComparison, withoutCurrency []string) *Problem {
	result := wishes.problem()
	for _, found := range []struct {
		problem *Problem
		also    string
	}{
		{years, years.Message + " This is about: "},
		{unsupportedConditions(unsupported), "The system cannot check this for the audience either: "},
		{&Problem{
			Kind:       NotUnderstood,
			Message:    "No audience was selected, because a part of the brief was not understood. Write that part in other words, or remove it.",
			Conditions: notUnderstood,
		}, "This was not understood either: "},
		{&Problem{
			Kind:       MissingPeriod,
			Message:    `The brief does not give an exact period for the audience. Write one next to it, for example "in the last 30 days".`,
			Conditions: withoutPeriod,
		}, "An exact period is also missing for: "},
		{&Problem{
			Kind:       MissingComparison,
			Message:    `The brief gives a number but does not say how to compare it. Write "at least" or "exactly" before it, whichever you mean.`,
			Conditions: withoutComparison,
		}, `"At least" or "exactly" is also missing for: `},
		{&Problem{
			Kind:       MissingCurrency,
			Message:    `The brief gives an amount for the audience without a currency. Write it in Turkish lira, for example "500 TL".`,
			Conditions: withoutCurrency,
		}, "The currency is also missing for: "},
	} {
		switch {
		case len(found.problem.Conditions) == 0:
		case result == nil:
			result = found.problem
		default:
			result.Message += " " + found.also + strings.Join(found.problem.Conditions, "; ") + "."
		}
	}
	return result
}

func yearProblem(quotes []string, now time.Time) *Problem {
	year := audience.CurrentYear(now)
	return &Problem{
		Kind: UnsupportedCondition,
		Message: fmt.Sprintf("The only calendar year the audience can use is the current one, %d, from 1 January until now. "+
			`Write "in %d", or a number of days until today, such as "in the last 90 days".`, year, year),
		Conditions: quotes,
	}
}

func unsupportedConditions(conditions []string) *Problem {
	return &Problem{
		Kind:       UnsupportedCondition,
		Message:    "The audience was not selected, because it needs something the system cannot check.",
		Conditions: conditions,
	}
}

// assignRoles requires a role for every token, once.
func assignRoles(answer segmentAnswer, tokens []masking.Token) error {
	for _, t := range answer.Tokens {
		token := findToken(tokens, t.Token)
		if token == nil || token.Role != "" {
			return llm.InvalidAnswer("The answer named a value that is not in the brief, or one twice.")
		}
		switch t.Role {
		case masking.RoleAudience, masking.RoleOffer, masking.RoleIgnored:
			token.Role = t.Role
		default:
			return llm.InvalidAnswer("The answer did not have the required form.")
		}
	}
	for i := range tokens {
		if tokens[i].Role == "" {
			return llm.InvalidAnswer("The answer did not say what every value in the brief is for.")
		}
		// These never belong in a message, whatever the model says.
		if tokens[i].Kind.Identifies() {
			tokens[i].Role = masking.RoleIgnored
			continue
		}
		// The marketer sees the ignored parts, so an offer cannot disappear unnoticed.
		inIgnoredPart := func(part string) bool { return strings.Contains(part, tokens[i].Placeholder()) }
		if tokens[i].Role == masking.RoleIgnored && !slices.ContainsFunc(answer.IgnoredParts, inIgnoredPart) {
			return llm.InvalidAnswer("The answer ignored a value of the brief without saying so.")
		}
	}
	return nil
}

// vaguePeriod matches periods without a number, such as "last month" and "geçen
// ay", which can mean a calendar month or 30 days, "last couple of months" and
// periods that begin at a date.
var vaguePeriod = regexp.MustCompile(`(?i)^(?:in |during |within )?(?:the )?(?:last|past|previous|this|son|ge[çc]en|geçtiğimiz|önceki|bu)\s+(?:week|month|year|hafta|ay|y[ıi]l)\p{L}*$|` +
	`\b(?:couple|few|several|some|recently|lately|since)\b|bir ?ka[çc]|(?:g[üu]n|hafta|ay|y[ıi]l)lard[ıi]r|s[üu]redir|zamand[ıi]r|zamanlarda| beri$`)

// isQuoteOf ignores case, spacing and special characters.
func isQuoteOf(quote, text string) bool {
	return normal(quote) != "" && strings.Contains(normal(text), normal(quote))
}

func normal(text string) string {
	return strings.ToLower(strings.Join(strings.Fields(masking.Plain(text)), " "))
}

// isNumberIn reports whether a value is only a number, and one of the text.
func isNumberIn(value, text string) bool {
	return value != "" && strings.Trim(value, "0123456789.,") == "" && slices.Contains(numbers.FindAllString(masking.Plain(text), -1), value)
}
