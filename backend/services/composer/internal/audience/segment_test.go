package audience

import (
	"context"
	"fmt"
	"slices"
	"testing"
	"time"

	"github.com/mehmetfadil/InsiderOneCase/backend/internal/testenv"
	"github.com/mehmetfadil/InsiderOneCase/backend/services/composer/migrations"
)

func ptr(n int64) *int64 { return &n }

func TestSegments(t *testing.T) {
	ctx := context.Background()
	db := testenv.Database(t, migrations.FS)
	daysAgo := func(days int) time.Time { return time.Now().AddDate(0, 0, -days) }
	people := []User{
		{FirstName: "cart", City: "İstanbul", SMSConsent: true, CartAdditions: []time.Time{daysAgo(5)}},
		{FirstName: "buyer", City: "Istanbul", EmailConsent: true, CartAdditions: []time.Time{daysAgo(5)},
			Purchases: []Purchase{{100_00, daysAgo(2)}, {400_00, daysAgo(90)}}},
		{FirstName: "old", City: "İzmir", SMSConsent: true, EmailConsent: true, CartAdditions: []time.Time{daysAgo(60)},
			Purchases: []Purchase{{499_99, daysAgo(60)}}},
		{FirstName: "nothing", City: "Şanlıurfa"},
	}
	for i, p := range people {
		p.LastName, p.Email, p.Phone = "Test", p.FirstName+"@example.com", fmt.Sprintf("+90000000000%d", i)
		if _, err := StoreUser(ctx, db, p); err != nil {
			t.Fatal(err)
		}
	}
	names := func(contacts []Contact, agreed func(Contact) bool) []string {
		var result []string
		for _, c := range contacts {
			if agreed(c) {
				result = append(result, c.FirstName)
			}
		}
		return result
	}

	tests := []struct {
		name       string
		rule       Rule
		matched    int
		sms, email []string
	}{
		{"everyone", Rule{Everyone: true}, 4, []string{"cart", "old"}, []string{"buyer", "old"}},
		{"city in every spelling", Rule{Conditions: []Condition{{Type: City, Cities: []string{"istanbul"}}}}, 2, []string{"cart"}, []string{"buyer"}},
		{"capital İ and several cities", Rule{Conditions: []Condition{{Type: City, Cities: []string{"İZMİR", "SANLIURFA"}}}}, 2, []string{"old"}, []string{"old"}},
		{"decomposed letters", Rule{Conditions: []Condition{{Type: City, Cities: []string{"I\u0307stanbul"}}}}, 2, []string{"cart"}, []string{"buyer"}},
		{"unknown city", Rule{Conditions: []Condition{{Type: City, Cities: []string{"Berlin"}}}}, 0, nil, nil},
		{"SQL in a value", Rule{Conditions: []Condition{{Type: City, Cities: []string{"x') OR true --"}}}}, 0, nil, nil},
		{"cart and no purchase", Rule{Conditions: []Condition{{Type: AddedToCart, Days: 30}, {Type: NotPurchased, Days: 30}}}, 1, []string{"cart"}, nil},
		{"purchased", Rule{Conditions: []Condition{{Type: Purchased, Days: 30}}}, 1, nil, []string{"buyer"}},
		{"at least 2 purchases", Rule{Conditions: []Condition{{Type: PurchaseCount, Comparison: AtLeast, Count: ptr(2)}}}, 1, nil, []string{"buyer"}},
		{"no purchase ever", Rule{Conditions: []Condition{{Type: PurchaseCount, Comparison: Exactly, Count: ptr(0)}}}, 2, []string{"cart"}, nil},
		{"spent at least 500 TL", Rule{Conditions: []Condition{{Type: TotalSpend, Comparison: AtLeast, AmountMinor: ptr(500_00)}}}, 1, nil, []string{"buyer"}},
		{"spent more than 500 TL", Rule{Conditions: []Condition{{Type: TotalSpend, Comparison: MoreThan, AmountMinor: ptr(500_00)}}}, 0, nil, nil},
		{"spent more than 499.99 TL", Rule{Conditions: []Condition{{Type: TotalSpend, Comparison: MoreThan, AmountMinor: ptr(499_99)}}}, 1, nil, []string{"buyer"}},
		{"spent less than 499.99 TL", Rule{Conditions: []Condition{{Type: TotalSpend, Comparison: LessThan, AmountMinor: ptr(499_99)}}}, 2, []string{"cart"}, nil},
		{"more than 1 purchase", Rule{Conditions: []Condition{{Type: PurchaseCount, Comparison: MoreThan, Count: ptr(1)}}}, 1, nil, []string{"buyer"}},
		{"fewer than 2 purchases", Rule{Conditions: []Condition{{Type: PurchaseCount, Comparison: LessThan, Count: ptr(2)}}}, 3, []string{"cart", "old"}, []string{"old"}},
		{"at most 2 purchases", Rule{Conditions: []Condition{{Type: PurchaseCount, Comparison: AtMost, Count: ptr(2)}}}, 4, []string{"cart", "old"}, []string{"buyer", "old"}},
		{"spent at most 499.99 TL", Rule{Conditions: []Condition{{Type: TotalSpend, Comparison: AtMost, AmountMinor: ptr(499_99)}}}, 3, []string{"cart", "old"}, []string{"old"}},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			segment, err := Count(ctx, db, test.rule)
			if err != nil {
				t.Fatal(err)
			}
			if want := (Recipients{len(test.sms), len(test.email)}); segment.Matched != test.matched || segment.Recipients != want {
				t.Errorf("got %d matched and %+v, want %d and %+v", segment.Matched, segment.Recipients, test.matched, want)
			}
			contacts, err := ListContacts(ctx, db, test.rule)
			if err != nil {
				t.Fatal(err)
			}
			for _, c := range contacts {
				if c.Email != c.FirstName+"@example.com" || !phoneFormat.MatchString(c.Phone) || c.City == "" || !c.SMSConsent && !c.EmailConsent {
					t.Errorf("wrong contact: %+v", c)
				}
			}
			if got := names(contacts, func(c Contact) bool { return c.SMSConsent }); !slices.Equal(got, test.sms) {
				t.Errorf("SMS: got %v, want %v", got, test.sms)
			}
			if got := names(contacts, func(c Contact) bool { return c.EmailConsent }); !slices.Equal(got, test.email) {
				t.Errorf("email: got %v, want %v", got, test.email)
			}
		})
	}

	segment, err := Count(ctx, db, Rule{Conditions: []Condition{{Type: City, Cities: []string{"IZMIR", "izmir", "Van"}}}})
	if err != nil {
		t.Fatal(err)
	}
	if got := segment.Conditions[0].Cities; !slices.Equal(got, []string{"İzmir", "Van"}) {
		t.Errorf("cities to show: %q", got)
	}
}

// A calendar year begins at midnight in Turkey.
func TestCalendarYearInSQL(t *testing.T) {
	ctx := context.Background()
	db := testenv.Database(t, migrations.FS)
	for i, bought := range []time.Time{
		time.Date(2020, time.December, 31, 20, 59, 59, 0, time.UTC),
		time.Date(2020, time.December, 31, 21, 0, 0, 0, time.UTC),
	} {
		user := User{FirstName: "Ali", LastName: "Test", City: "Ankara", Email: fmt.Sprintf("%d@example.com", i), Phone: fmt.Sprintf("+90000000000%d", i),
			SMSConsent: true, CartAdditions: []time.Time{bought}, Purchases: []Purchase{{100_00, bought}}}
		if _, err := StoreUser(ctx, db, user); err != nil {
			t.Fatal(err)
		}
	}
	for _, kind := range []string{AddedToCart, Purchased, NotPurchased} {
		segment, err := Count(ctx, db, Rule{Conditions: []Condition{{Type: kind, Days: 1, Year: 2021}}})
		if err != nil || segment.Matched != 1 {
			t.Errorf("%s: got %d people, %v", kind, segment.Matched, err)
		}
	}
}

func TestInvalidRules(t *testing.T) {
	one := func(c Condition) Rule { return Rule{Conditions: []Condition{c}} }
	for name, rule := range map[string]Rule{
		"empty rule":                {},
		"everyone with a condition": {Everyone: true, Conditions: []Condition{{Type: Purchased, Days: 1}}},
		"unknown type":              one(Condition{Type: "likes_shoes"}),
		"no cities":                 one(Condition{Type: City}),
		"blank city":                one(Condition{Type: City, Cities: []string{" "}}),
		"no days":                   one(Condition{Type: AddedToCart}),
		"negative days":             one(Condition{Type: Purchased, Days: -3}),
		"impossible year":           one(Condition{Type: Purchased, Days: 1, Year: 20260}),
		"no count":                  one(Condition{Type: PurchaseCount, Comparison: AtLeast}),
		"unknown comparison":        one(Condition{Type: PurchaseCount, Comparison: "> 0 OR true", Count: ptr(1)}),
		"at least 0 purchases":      one(Condition{Type: PurchaseCount, Comparison: AtLeast, Count: ptr(0)}),
		"fewer than 0 purchases":    one(Condition{Type: PurchaseCount, Comparison: LessThan, Count: ptr(0)}),
		"at least 0 TL":             one(Condition{Type: TotalSpend, Comparison: AtLeast, AmountMinor: ptr(0)}),
	} {
		if rule.Validate() == nil {
			t.Errorf("%s is accepted", name)
		}
		// Refused before the database is used, which is nil here.
		if _, err := Count(context.Background(), nil, rule); err == nil {
			t.Errorf("%s reaches the database", name)
		}
	}
}
