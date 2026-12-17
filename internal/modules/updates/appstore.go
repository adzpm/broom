package updates

import (
	"encoding/json"
	"errors"
	"net/url"
	"regexp"
	"strconv"
	"strings"

	"github.com/adzpm/broom/internal/env"
	"github.com/adzpm/broom/internal/plist"
)

// An application from the Mac App Store has the App Store's receipt in
// its bundle. Apple's public lookup answers, by bundle identifier, what
// version the App Store of a country offers. broom asks it in the
// country of the App Store account this Mac uses, which macOS keeps in
// the preferences of its store agent; without that, in the country of
// the Mac's region.

// lookupHost is Apple's public lookup endpoint.
const lookupHost = "itunes.apple.com"

// maxLookup bounds an answer of the lookup.
const maxLookup = 1 << 20

// maxResults bounds the results of one answer looked at.
const maxResults = 50

// What reading a preference file for the country may cost.
const (
	maxPrefs       = 4 << 20
	maxPrefsDepth  = 32
	maxPrefsValues = 200_000
)

var errNotLookup = errors.New("the answer is not one of the App Store's lookup")

// bundleID is the shape of a bundle identifier that is asked about.
var bundleID = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9.\-_]{0,254}$`)

// lookupURL is the question about one application.
func lookupURL(id, country string) string {
	q := url.Values{}
	q.Set("bundleId", id)
	q.Set("country", country)
	q.Set("entity", "macSoftware")

	return "https://" + lookupHost + "/lookup?" + q.Encode()
}

// storeItem is what the lookup says of an application.
type storeItem struct {
	Version   string
	MinSystem string
	TrackID   int64
}

// parseLookup takes the entry of an application out of an answer of
// the lookup: the one for macOS with this very bundle identifier. It
// reports false when the App Store of that country does not list it.
func parseLookup(data []byte, id string) (storeItem, bool, error) {
	var answer struct {
		ResultCount int `json:"resultCount"` //nolint:tagliatelle // Apple's name
		Results     []struct {
			Kind      string `json:"kind"`
			BundleID  string `json:"bundleId"` //nolint:tagliatelle // Apple's name
			Version   string `json:"version"`
			MinSystem string `json:"minimumOsVersion"` //nolint:tagliatelle // Apple's name
			TrackID   int64  `json:"trackId"`          //nolint:tagliatelle // Apple's name
		} `json:"results"`
	}

	if err := json.Unmarshal(data, &answer); err != nil || answer.Results == nil && answer.ResultCount != 0 {
		return storeItem{}, false, errNotLookup
	}

	for i, r := range answer.Results {
		if i >= maxResults {
			break
		}

		if !strings.EqualFold(r.BundleID, id) || r.Kind != "mac-software" || r.Version == "" ||
			len(r.Version) > maxVersionLength {
			continue
		}

		return storeItem{
			Version: clipVersion(r.Version), MinSystem: clipVersion(r.MinSystem), TrackID: max(r.TrackID, 0),
		}, true, nil
	}

	return storeItem{}, false, nil
}

// storePage is where the App Store shows an application, from its
// number alone: nothing the answer said is passed on but digits.
func storePage(trackID int64) string {
	if trackID <= 0 {
		return ""
	}

	return "macappstore://apps.apple.com/app/id" + strconv.FormatInt(trackID, 10) + "?mt=12"
}

// country is the two letters of the App Store the lookup asks: the
// storefront of the account macOS keeps, else the region of the Mac,
// else the United States. A sandbox says it in its own file.
func country(e env.Env, fixture *sandboxFile) string {
	if fixture != nil {
		return clean2(fixture.Country, "us")
	}

	prefs := e.HomePath("Library", "Preferences")

	if dict := readPrefs(prefs + "/com.apple.itunesstored.plist"); dict != nil {
		if s, ok := dict["AccountsNotificationPlugin.ActiveStorefrontIdentifier"].(string); ok {
			id, _, _ := strings.Cut(s, "-")
			if cc, ok := storefronts[strings.TrimSpace(id)]; ok {
				return cc
			}
		}
	}

	if dict := readPrefs(prefs + "/.GlobalPreferences.plist"); dict != nil {
		if s, ok := dict["AppleLocale"].(string); ok {
			// en_US, ru_AM, zh-Hans_CN, sr_Latn_RS@calendar=...
			s, _, _ = strings.Cut(s, "@")
			if i := strings.LastIndexAny(s, "_-"); i >= 0 {
				return clean2(s[i+1:], "us")
			}
		}
	}

	return "us"
}

// clean2 is a country code of two letters, lower case, or the fallback.
func clean2(s, fallback string) string {
	s = strings.ToLower(strings.TrimSpace(s))
	if len(s) == 2 && s[0] >= 'a' && s[0] <= 'z' && s[1] >= 'a' && s[1] <= 'z' {
		return s
	}

	return fallback
}

func readPrefs(path string) map[string]any {
	data, err := plist.ReadRegular(path, maxPrefs)
	if err != nil {
		return nil
	}

	dict, err := plist.DecodeDict(data, plist.Limits{Size: maxPrefs, Depth: maxPrefsDepth, Nodes: maxPrefsValues})
	if err != nil {
		return nil
	}

	return dict
}

// storefronts maps the numbers of the App Store's storefronts to their
// countries.
var storefronts = map[string]string{
	"143441": "us", "143442": "fr", "143443": "de", "143444": "gb", "143445": "at", "143446": "be",
	"143447": "fi", "143448": "gr", "143449": "ie", "143450": "it", "143451": "lu", "143452": "nl",
	"143453": "pt", "143454": "es", "143455": "ca", "143456": "se", "143457": "no", "143458": "dk",
	"143459": "ch", "143460": "au", "143461": "nz", "143462": "jp", "143463": "hk", "143464": "sg",
	"143465": "cn", "143466": "kr", "143467": "in", "143468": "mx", "143469": "ru", "143470": "tw",
	"143471": "vn", "143472": "za", "143473": "my", "143474": "ph", "143475": "th", "143476": "id",
	"143477": "pk", "143478": "pl", "143479": "sa", "143480": "tr", "143481": "ae", "143482": "hu",
	"143483": "cl", "143485": "pa", "143486": "lk", "143487": "ro", "143489": "cz", "143491": "il",
	"143492": "ua", "143493": "kw", "143494": "hr", "143495": "cr", "143496": "sk", "143497": "lb",
	"143498": "qa", "143499": "si", "143501": "co", "143502": "ve", "143503": "br", "143504": "gt",
	"143505": "ar", "143506": "sv", "143507": "pe", "143508": "do", "143509": "ec", "143510": "hn",
	"143511": "jm", "143512": "ni", "143513": "py", "143514": "uy", "143515": "mo", "143516": "eg",
	"143517": "kz", "143518": "ee", "143519": "lv", "143520": "lt", "143521": "mt", "143523": "md",
	"143524": "am", "143525": "bw", "143526": "bg", "143528": "jo", "143529": "ke", "143530": "mk",
	"143531": "mg", "143532": "ml", "143533": "mu", "143534": "ne", "143535": "sn", "143536": "tn",
	"143537": "ug", "143538": "ai", "143539": "bs", "143540": "ag", "143541": "bb", "143542": "bm",
	"143543": "vg", "143544": "ky", "143545": "dm", "143546": "gd", "143547": "ms", "143548": "kn",
	"143549": "lc", "143550": "vc", "143551": "tt", "143552": "tc", "143553": "gy", "143554": "sr",
	"143555": "bz", "143556": "bo", "143557": "cy", "143558": "is", "143559": "bh", "143560": "bn",
	"143561": "ng", "143562": "om", "143563": "dz", "143564": "ao", "143565": "by", "143566": "uz",
	"143568": "az", "143571": "ye", "143572": "tz", "143573": "gh", "143575": "al", "143576": "bj",
	"143577": "bt", "143578": "bf", "143579": "kh", "143580": "cv", "143581": "td", "143582": "cg",
	"143583": "fj", "143584": "gm", "143585": "gw", "143586": "kg", "143587": "la", "143588": "lr",
	"143589": "mw", "143590": "mr", "143591": "fm", "143592": "mn", "143593": "mz", "143594": "na",
	"143595": "pw", "143597": "pg", "143598": "st", "143599": "sc", "143600": "sl", "143601": "sb",
	"143602": "sz", "143603": "tj", "143604": "tm", "143605": "zw",
}
