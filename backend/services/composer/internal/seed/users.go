package seed

import (
	"fmt"
	"math/rand/v2"
	"strings"
	"time"

	"github.com/mehmetfadil/InsiderOneCase/backend/services/composer/internal/audience"
)

const userCount = 3000

// The lengths differ a lot on purpose: a personalized message can fit the
// character limit for one person and exceed it for another.
var firstNames = []string{
	"Ali", "Can", "Efe", "Ece", "Su", "Naz", "Ayşe", "Fatma", "Zeynep", "Elif",
	"Merve", "Büşra", "Şeyma", "Gül", "İrem", "Özge", "Çağla", "Sümeyye", "Mehmet", "Mustafa",
	"Ahmet", "Hüseyin", "İbrahim", "Ömer", "Yusuf", "Emre", "Burak", "Çağrı", "Uğur", "Oğuzhan",
	"Gökhan", "Süleyman", "Muhammed", "Abdullah", "Abdurrahman", "Abdülkadir", "Bahattin", "Selahattin",
}

// Given to a part of the users, after a common first name.
var doubleNames = []string{
	"Fatma Zehra", "Ayşe Nur", "Elif Sena", "Zeynep Sude", "Mehmet Emin", "Ahmet Can",
	"Muhammed Mustafa", "Muhammed Abdullah", "Abdurrahman Gazi", "Mehmet Abdülkadir",
}

var lastNames = []string{
	"Ak", "Er", "Öz", "Kaya", "Demir", "Şahin", "Çelik", "Yıldız", "Yıldırım", "Öztürk",
	"Aydın", "Özdemir", "Arslan", "Doğan", "Kılıç", "Aslan", "Çetin", "Koç", "Kurt", "Güneş",
	"Karaoğlu", "Büyükşahin", "Küçükkaraca", "Hacıibrahimoğlu",
}

// Shares in percent, adding up to 100.
var cities = []struct {
	name  string
	share int
}{
	{"İstanbul", 35}, {"Ankara", 14}, {"İzmir", 11}, {"Bursa", 8}, {"Antalya", 8},
	{"Adana", 6}, {"Konya", 6}, {"Gaziantep", 5}, {"Kayseri", 4}, {"Eskişehir", 3},
}

var toASCII = strings.NewReplacer("ç", "c", "ğ", "g", "ı", "i", "ö", "o", "ş", "s", "ü", "u", " ", ".")

// users returns the same people on every call, with their history dated back
// from now.
func users(now time.Time) []audience.User {
	r := rand.New(rand.NewPCG(1, 2))
	chance := func(percent int) bool { return r.IntN(100) < percent }
	pick := func(list []string) string { return list[r.IntN(len(list))] }
	// daysAgo returns a time at least min and less than max days before now.
	daysAgo := func(min, max int) time.Time {
		const day = 24 * time.Hour
		return now.Add(-time.Duration(min)*day - time.Duration(r.Int64N(int64(max-min)*int64(day))))
	}

	all := make([]audience.User, userCount)
	for i := range all {
		u := &all[i]
		u.FirstName = pick(firstNames)
		if chance(10) {
			u.FirstName = pick(doubleNames)
		}
		u.LastName = pick(lastNames)
		// The number makes both unique. No real mobile number starts with +90000.
		u.Email = fmt.Sprintf("%s.%d@example.com", toASCII.Replace(strings.ToLower(u.FirstName+" "+u.LastName)), i+1)
		u.Phone = fmt.Sprintf("+90000%07d", i+1)

		for n, city := r.IntN(100), 0; ; city++ {
			if n -= cities[city].share; n < 0 {
				u.City = cities[city].name
				break
			}
		}
		u.SMSConsent, u.EmailConsent = chance(65), chance(65)

		// Recent history stays clear of the 30 day mark, so that "the last 30
		// days" keeps its meaning for a few days after the first start.
		cart := func(count, min, max int) {
			for range count {
				u.CartAdditions = append(u.CartAdditions, daysAgo(min, max))
			}
		}
		buy := func(count, min, max int) {
			for range count {
				amount := 5_000 + r.Int64N(75_000) // 50 to 800 TL
				if chance(10) {
					amount *= 3 + r.Int64N(8) // a few large orders
				}
				u.Purchases = append(u.Purchases, audience.Purchase{AmountMinor: amount, At: daysAgo(min, max)})
			}
		}
		if chance(45) {
			cart(1+r.IntN(3), 0, 27)
		}
		if chance(45) {
			cart(1+r.IntN(4), 33, 180)
		}
		if chance(30) {
			buy(1+r.IntN(2), 0, 27)
		}
		if chance(50) {
			buy(1+r.IntN(6), 33, 365)
		}
	}
	return all
}
