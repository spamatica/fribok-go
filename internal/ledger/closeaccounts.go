package ledger

import (
	"context"
	"regexp"
	"strings"
)

// NewAccount is an account that closing proposes to add to the chart.
type NewAccount struct {
	Number, Name string
}

// standardCloseNames are the BAS names of the accounts closing proposes, used
// when such an account has to be added because the chart lacks it.
var standardCloseNames = map[string]string{
	"2010": "Eget kapital",
	"2019": "Årets resultat",
	"2067": "Balanserat överskott eller underskott",
	"2068": "Överskott eller underskott från föregående år",
	"2069": "Årets resultat",
	"2091": "Balanserad vinst eller förlust",
	"2098": "Vinst eller förlust från föregående år",
	"2099": "Årets resultat",
	"2910": "Eget kapital",
	"2919": "Redovisat resultat",
	"2997": "Balanserad vinst/förlust",
	"2999": "Redovisat resultat",
}

var closeAccountRe = regexp.MustCompile(`^2[0-9]{3}$`)

// MissingCloseAccounts returns those of the result and carry accounts that
// exist neither in the company's chart nor in its template, and so would have
// to be added as custom accounts (type S, equity) before closing. Only numbers
// in the equity range 2000–2999 are proposed; anything else is left to the
// ordinary validation of closing.
func (s *Store) MissingCloseAccounts(ctx context.Context, companyID int64, resultAcct, carryAcct string) ([]NewAccount, error) {
	resultAcct, carryAcct = strings.TrimSpace(resultAcct), strings.TrimSpace(carryAcct)
	var out []NewAccount
	for _, a := range []struct{ num, fallback string }{
		{resultAcct, "Årets resultat"},
		{carryAcct, "Balanserat resultat"},
	} {
		if !closeAccountRe.MatchString(a.num) || (len(out) > 0 && out[0].Number == a.num) {
			continue
		}
		ok, err := s.accountAvailable(ctx, companyID, a.num)
		if err != nil {
			return nil, err
		}
		if ok {
			continue
		}
		name := standardCloseNames[a.num]
		if name == "" {
			name = a.fallback
		}
		out = append(out, NewAccount{a.num, name})
	}
	return out, nil
}

// AddCloseAccounts adds the accounts MissingCloseAccounts reports as custom
// equity accounts (type S) and returns them. It does nothing if none are
// missing.
func (s *Store) AddCloseAccounts(ctx context.Context, companyID int64, resultAcct, carryAcct string) ([]NewAccount, error) {
	missing, err := s.MissingCloseAccounts(ctx, companyID, resultAcct, carryAcct)
	if err != nil {
		return nil, err
	}
	for _, a := range missing {
		if err := s.AddAccount(ctx, companyID, a.Number, a.Name, "S"); err != nil {
			return nil, err
		}
	}
	return missing, nil
}

// CloseGuide explains, for a company form, how a year is customarily closed
// and which accounts closing uses. It is written for people with little
// bookkeeping background.
type CloseGuide struct {
	Heading string
	Paras   []string
}

// CloseGuideFor returns the guide for a company form (SIE #FTYP code; "" if
// not set).
func CloseGuideFor(ftyp string) CloseGuide {
	switch ftyp {
	case "E":
		return CloseGuide{"Så avslutas året i en enskild firma", []string{
			"Du och firman är samma juridiska person. Det finns därför ingen vinstutdelning: årets resultat, ditt eget kapital och dina uttag och insättningar hamnar alla på kontot för eget kapital.",
			"Årets resultat bokförs på 2019 (i äldre kontoplaner 2919). I nästa års ingående balanser läggs det på 2010 (2910) Eget kapital tillsammans med saldona på dina egna uttag och insättningar (2011–2018), så att de börjar om från noll.",
			"Egna uttag är ingen kostnad och påverkar inte resultatet. Resultatet är det du beskattas för och redovisas i NE-bilagan till inkomstdeklarationen.",
		}}
	case "I", "S", "TSF":
		return CloseGuide{"Så avslutas året i en ideell förening, stiftelse eller trossamfund", []string{
			"Föreningen går inte med vinst utan med överskott eller underskott. Det bokförs som årets resultat på 2069.",
			"I nästa års ingående balanser flyttas det till 2068 (överskott eller underskott från föregående år), som visar vad föreningen sparat eller gått back genom åren.",
			"Räkenskapsåret avslutas vanligtvis före årsmötet. Där läggs resultat- och balansräkning fram, revisorerna lämnar sin berättelse och årsmötet beslutar om ansvarsfrihet för styrelsen och om överskottet ska sparas eller användas.",
		}}
	case "HB", "KB":
		return CloseGuide{"Så avslutas året i ett handels- eller kommanditbolag", []string{
			"Resultatet tillhör delägarna och fördelas mellan dem enligt bolagsavtalet. Därför föreslår programmet inga konton: fördelningen görs för hand.",
			"Bokför först fördelningen med en egen verifikation på delägarnas konton för årets resultat (2019, 2029 …) och ange sedan det kontot som konto för årets resultat här. Som balanserat resultat anges delägarnas konto för eget kapital (2010, 2020 …).",
			"Varje delägare beskattas för sin andel av resultatet.",
		}}
	case "":
		return CloseGuide{"Så avslutas året", []string{
			"Ingen företagsform är angiven, så förslaget utgår från aktiebolag. Ange företagsformen på företagssidan för att få rätt konton och rätt förklaring.",
			"Årets resultat bokförs på ett eget konto i eget kapital och flyttas till ett konto för balanserat resultat i nästa års ingående balanser.",
		}}
	default: // AB, EK, BRF and the like
		return CloseGuide{"Så avslutas året i ett aktiebolag, en ekonomisk förening eller en bostadsrättsförening", []string{
			"Årets resultat, vinst eller förlust, bokförs på 2099 (i äldre kontoplaner 2999). I nästa års ingående balanser flyttas det till 2098 (2091, 2997 i äldre planer), balanserat resultat, som visar vad bolaget sparat genom åren.",
			"Vinsten delas inte ut av sig själv. Det beslutar årsstämman eller föreningsstämman om, vanligen i samband med att årsredovisningen fastställs.",
			"Bokför skatt och bokslutsdispositioner (till exempel avsättning till periodiseringsfond) innan du avslutar, eftersom de ändrar årets resultat.",
		}}
	}
}
