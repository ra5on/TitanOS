package api

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/ra5on/TitanOS/backend/internal/auth"
	"github.com/ra5on/TitanOS/backend/internal/toolcatalog"
)

// Weather and football of the personal Agent (1.54, PLAN §142/§143, owner
// 29.11.2026: the Agent named 18 Uhr for a match at 19.30 Uhr and gave the
// weather of Berlin for the postcodes 56170 and 56410). Facts that change
// come from services built for them, not from pages a model reads:
//
//   - weather from Open-Meteo (no key): a German, Austrian or Swiss
//     postcode through Zippopotam (Open-Meteo's own search finds no
//     postcodes, checked live 29.11.2026), a place name through the
//     geocoding of Open-Meteo; never a place nobody named;
//   - football from OpenLigaDB (no key): matchdays, kick-off times in the
//     zone of the NAS (converted here, the model never computes them) and
//     results.
//
// Both send only a place, a league or a team to the internet: they follow
// the internet rule of web_search (Web).

// personalFactsBase are the addresses of the services; tests set their own.
type personalFactsBase struct {
	Zip, Geo, Forecast, Liga string
}

var personalFactsDefault = personalFactsBase{
	Zip:      "https://api.zippopotam.us",
	Geo:      "https://geocoding-api.open-meteo.com/v1/search",
	Forecast: "https://api.open-meteo.com/v1/forecast",
	Liga:     "https://api.openligadb.de",
}

func (s *Server) personalFacts() personalFactsBase {
	if s.personal.facts != nil {
		return *s.personal.facts
	}
	return personalFactsDefault
}

var personalFactsClient = &http.Client{Timeout: 15 * time.Second}

// personalFactsGet reads one JSON answer of a service (at most 2 MiB).
func (s *Server) personalFactsGet(ctx context.Context, address string, into any) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, address, nil)
	if err != nil {
		return err
	}
	req.Header.Set("User-Agent", "TitanOS/"+s.opts.Version)
	req.Header.Set("Accept", "application/json")
	res, err := personalFactsClient.Do(req)
	if err != nil {
		return fmt.Errorf("the service did not answer: %w", err)
	}
	defer res.Body.Close()
	if res.StatusCode == http.StatusNotFound {
		return errPersonalFactNotFound
	}
	if res.StatusCode != http.StatusOK {
		return fmt.Errorf("the service answered %d", res.StatusCode)
	}
	return json.NewDecoder(io.LimitReader(res.Body, 2<<20)).Decode(into)
}

var errPersonalFactNotFound = errors.New("not found")

func (s *Server) personalZone() *time.Location {
	if s.opts.PIM != nil {
		return s.opts.PIM.Zone()
	}
	return time.Local
}

type personalPlace struct {
	Name     string  `json:"name"`
	Postcode string  `json:"postcode,omitempty"`
	Region   string  `json:"region,omitempty"`
	Country  string  `json:"country,omitempty"`
	Lat      float64 `json:"latitude"`
	Lon      float64 `json:"longitude"`
}

var personalPostcode = regexp.MustCompile(`^\d{4,5}$`)

// personalFindPlace resolves a postcode or a place name. "Bendorf,
// Rheinland-Pfalz" picks the place of that region; without one the
// largest place of the name, the others are named as alternatives.
func (s *Server) personalFindPlace(ctx context.Context, place, country string) (personalPlace, []personalPlace, error) {
	base := s.personalFacts()
	place = strings.TrimSpace(place)
	country = strings.ToUpper(strings.TrimSpace(country))
	if country == "" {
		country = "DE"
		if len(place) == 4 && personalPostcode.MatchString(place) {
			country = "AT" // a German postcode has five digits; CH and AT four
		}
	}
	if personalPostcode.MatchString(place) {
		var z struct {
			Country string `json:"country"`
			Places  []struct {
				Name  string `json:"place name"`
				Lat   string `json:"latitude"`
				Lon   string `json:"longitude"`
				State string `json:"state"`
			} `json:"places"`
		}
		err := s.personalFactsGet(ctx, base.Zip+"/"+url.PathEscape(strings.ToLower(country))+"/"+url.PathEscape(place), &z)
		if errors.Is(err, errPersonalFactNotFound) || err == nil && len(z.Places) == 0 {
			return personalPlace{}, nil, fmt.Errorf("the postcode %s %s is unknown", country, place)
		}
		if err != nil {
			return personalPlace{}, nil, err
		}
		var all []personalPlace
		for _, p := range z.Places {
			lat, err1 := strconv.ParseFloat(p.Lat, 64)
			lon, err2 := strconv.ParseFloat(p.Lon, 64)
			if err1 != nil || err2 != nil {
				continue
			}
			all = append(all, personalPlace{Name: p.Name, Postcode: place, Region: p.State, Country: z.Country, Lat: lat, Lon: lon})
		}
		if len(all) == 0 {
			return personalPlace{}, nil, fmt.Errorf("the postcode %s %s has no position", country, place)
		}
		return all[0], all[1:], nil
	}
	name, region, _ := strings.Cut(place, ",")
	name, region = strings.TrimSpace(name), strings.ToLower(strings.TrimSpace(region))
	var g struct {
		Results []struct {
			Name       string   `json:"name"`
			Lat        float64  `json:"latitude"`
			Lon        float64  `json:"longitude"`
			Country    string   `json:"country"`
			Code       string   `json:"country_code"`
			Admin1     string   `json:"admin1"`
			Admin3     string   `json:"admin3"`
			Population int      `json:"population"`
			Postcodes  []string `json:"postcodes"`
		} `json:"results"`
	}
	q := url.Values{"name": {name}, "count": {"10"}, "language": {"de"}, "format": {"json"}, "countryCode": {country}}
	if err := s.personalFactsGet(ctx, base.Geo+"?"+q.Encode(), &g); err != nil {
		return personalPlace{}, nil, err
	}
	var all []personalPlace
	best, bestPop := -1, -1
	for _, r := range g.Results {
		if region != "" && !strings.Contains(strings.ToLower(r.Admin1+" "+r.Admin3), region) {
			continue
		}
		p := personalPlace{Name: r.Name, Region: r.Admin1, Country: r.Country, Lat: r.Lat, Lon: r.Lon}
		if len(r.Postcodes) > 0 {
			p.Postcode = r.Postcodes[0]
		}
		all = append(all, p)
		if r.Population > bestPop {
			best, bestPop = len(all)-1, r.Population
		}
	}
	if best < 0 {
		return personalPlace{}, nil, fmt.Errorf("no place %q found", place)
	}
	chosen := all[best]
	others := append(append([]personalPlace{}, all[:best]...), all[best+1:]...)
	return chosen, others[:min(len(others), 4)], nil
}

// personalWeatherCodes are the WMO codes of Open-Meteo in words.
var personalWeatherCodes = map[int][2]string{
	0: {"klar", "clear"}, 1: {"überwiegend klar", "mainly clear"}, 2: {"teils bewölkt", "partly cloudy"}, 3: {"bedeckt", "overcast"},
	45: {"Nebel", "fog"}, 48: {"Nebel mit Reif", "rime fog"},
	51: {"leichter Nieselregen", "light drizzle"}, 53: {"Nieselregen", "drizzle"}, 55: {"starker Nieselregen", "dense drizzle"},
	56: {"gefrierender Nieselregen", "freezing drizzle"}, 57: {"starker gefrierender Nieselregen", "dense freezing drizzle"},
	61: {"leichter Regen", "slight rain"}, 63: {"Regen", "rain"}, 65: {"starker Regen", "heavy rain"},
	66: {"gefrierender Regen", "freezing rain"}, 67: {"starker gefrierender Regen", "heavy freezing rain"},
	71: {"leichter Schneefall", "slight snow"}, 73: {"Schneefall", "snow"}, 75: {"starker Schneefall", "heavy snow"}, 77: {"Schneegriesel", "snow grains"},
	80: {"leichte Regenschauer", "slight showers"}, 81: {"Regenschauer", "showers"}, 82: {"heftige Regenschauer", "violent showers"},
	85: {"leichte Schneeschauer", "slight snow showers"}, 86: {"Schneeschauer", "snow showers"},
	95: {"Gewitter", "thunderstorm"}, 96: {"Gewitter mit Hagel", "thunderstorm with hail"}, 99: {"Gewitter mit starkem Hagel", "thunderstorm with heavy hail"},
}

func personalWeatherWord(code int, english bool) string {
	if w, ok := personalWeatherCodes[code]; ok {
		return pick(english, w[0], w[1])
	}
	return fmt.Sprintf("Code %d", code)
}

func (s *Server) personalWeather(ctx context.Context, place, country string, days int, english bool) (string, error) {
	if strings.TrimSpace(place) == "" {
		return "", errors.New("place is required: a postcode or a place the person named – never assume one")
	}
	days = max(1, min(days, 7))
	if days == 1 {
		days = 2 // today and tomorrow: "morgen" is the most asked
	}
	chosen, others, err := s.personalFindPlace(ctx, place, country)
	if err != nil {
		return "", err
	}
	q := url.Values{
		"latitude": {strconv.FormatFloat(chosen.Lat, 'f', 4, 64)}, "longitude": {strconv.FormatFloat(chosen.Lon, 'f', 4, 64)},
		"current":       {"temperature_2m,apparent_temperature,relative_humidity_2m,precipitation,weather_code,wind_speed_10m,wind_gusts_10m"},
		"hourly":        {"temperature_2m,precipitation_probability,weather_code"},
		"daily":         {"weather_code,temperature_2m_max,temperature_2m_min,precipitation_sum,precipitation_probability_max,wind_speed_10m_max,sunrise,sunset"},
		"timezone":      {"auto"},
		"forecast_days": {strconv.Itoa(days)},
	}
	var f struct {
		Timezone string `json:"timezone"`
		Current  struct {
			Time     string  `json:"time"`
			Temp     float64 `json:"temperature_2m"`
			Feels    float64 `json:"apparent_temperature"`
			Humidity float64 `json:"relative_humidity_2m"`
			Rain     float64 `json:"precipitation"`
			Code     int     `json:"weather_code"`
			Wind     float64 `json:"wind_speed_10m"`
			Gusts    float64 `json:"wind_gusts_10m"`
		} `json:"current"`
		Hourly struct {
			Time []string  `json:"time"`
			Temp []float64 `json:"temperature_2m"`
			Prob []float64 `json:"precipitation_probability"`
			Code []int     `json:"weather_code"`
		} `json:"hourly"`
		Daily struct {
			Time    []string  `json:"time"`
			Code    []int     `json:"weather_code"`
			Max     []float64 `json:"temperature_2m_max"`
			Min     []float64 `json:"temperature_2m_min"`
			Rain    []float64 `json:"precipitation_sum"`
			Prob    []float64 `json:"precipitation_probability_max"`
			Wind    []float64 `json:"wind_speed_10m_max"`
			Sunrise []string  `json:"sunrise"`
			Sunset  []string  `json:"sunset"`
		} `json:"daily"`
	}
	if err := s.personalFactsGet(ctx, s.personalFacts().Forecast+"?"+q.Encode(), &f); err != nil {
		return "", err
	}
	label := chosen.Name
	if chosen.Postcode != "" {
		label = chosen.Postcode + " " + label
	}
	if chosen.Region != "" {
		label += " (" + chosen.Region + ")"
	}
	day := func(iso string) string {
		t, err := time.Parse("2006-01-02", iso)
		if err != nil {
			return iso
		}
		return personalWeekday(t, english) + ", " + t.Format("02.01.2006")
	}
	clock := func(iso string) string {
		if _, hm, ok := strings.Cut(iso, "T"); ok {
			return hm
		}
		return iso
	}
	var daily []map[string]any
	for i, d := range f.Daily.Time {
		at := func(v []float64) any {
			if i < len(v) {
				return v[i]
			}
			return nil
		}
		e := map[string]any{"day": day(d), "max_c": at(f.Daily.Max), "min_c": at(f.Daily.Min), "rain_mm": at(f.Daily.Rain),
			"rain_probability_percent": at(f.Daily.Prob), "wind_max_kmh": at(f.Daily.Wind)}
		if i < len(f.Daily.Code) {
			e["sky"] = personalWeatherWord(f.Daily.Code[i], english)
		}
		if i < len(f.Daily.Sunrise) && i < len(f.Daily.Sunset) {
			e["sunrise"], e["sunset"] = clock(f.Daily.Sunrise[i]), clock(f.Daily.Sunset[i])
		}
		daily = append(daily, e)
	}
	// Every third hour from now on for a day: "heute Abend", "morgen früh".
	var hourly []map[string]any
	now := f.Current.Time
	for i, t := range f.Hourly.Time {
		if t < now[:min(len(now), 13)] || len(hourly) >= 9 {
			continue
		}
		if h, err := time.Parse("2006-01-02T15:04", t); err != nil || h.Hour()%3 != 0 {
			continue
		}
		e := map[string]any{"time": day(t[:10]) + " " + clock(t)}
		if i < len(f.Hourly.Temp) {
			e["temperature_c"] = f.Hourly.Temp[i]
		}
		if i < len(f.Hourly.Prob) {
			e["rain_probability_percent"] = f.Hourly.Prob[i]
		}
		if i < len(f.Hourly.Code) {
			e["sky"] = personalWeatherWord(f.Hourly.Code[i], english)
		}
		hourly = append(hourly, e)
	}
	out := map[string]any{
		"place": label, "timezone": f.Timezone,
		"source": "Open-Meteo (open-meteo.com), Ort: " + map[bool]string{true: "Zippopotam (Postleitzahl)", false: "Open-Meteo Geocoding"}[chosen.Postcode != "" && personalPostcode.MatchString(strings.TrimSpace(place))],
		"now": map[string]any{"time": day(f.Current.Time[:min(len(f.Current.Time), 10)]) + " " + clock(f.Current.Time),
			"temperature_c": f.Current.Temp, "feels_like_c": f.Current.Feels, "humidity_percent": f.Current.Humidity,
			"rain_mm": f.Current.Rain, "sky": personalWeatherWord(f.Current.Code, english), "wind_kmh": f.Current.Wind, "gusts_kmh": f.Current.Gusts},
		"next_hours": hourly, "days": daily,
		"note": "Nenne den Ort aus \"place\" und nur diese Werte.",
	}
	if len(others) > 0 {
		var names []string
		for _, o := range others {
			names = append(names, strings.TrimSpace(o.Postcode+" "+o.Name+" ("+o.Region+")"))
		}
		out["other_places_of_this_name"] = names
		out["note"] = "Nenne den Ort aus \"place\" und nur diese Werte. Es gibt weitere Orte dieses Namens (other_places_of_this_name): sag, welcher gemeint ist, oder frag nach."
	}
	data, err := json.Marshal(out)
	return string(data), err
}

func personalWeekday(t time.Time, english bool) string {
	if english {
		return t.Weekday().String()[:3]
	}
	return []string{"So", "Mo", "Di", "Mi", "Do", "Fr", "Sa"}[t.Weekday()]
}

// personalLeagues are the leagues the football tool names in its
// description; others pass when OpenLigaDB knows their shortcut.
var personalLeagues = map[string]string{
	"bl1": "1. Bundesliga", "bl2": "2. Bundesliga", "bl3": "3. Liga", "dfb": "DFB-Pokal",
}

var personalLeagueCode = regexp.MustCompile(`^[a-z0-9]{2,16}$`)

type personalLigaMatch struct {
	DateUTC  string `json:"matchDateTimeUTC"`
	Finished bool   `json:"matchIsFinished"`
	League   string `json:"leagueName"`
	Season   int    `json:"leagueSeason"`
	Group    struct {
		Name  string `json:"groupName"`
		Order int    `json:"groupOrderID"`
	} `json:"group"`
	Team1   struct{ TeamName, ShortName string } `json:"team1"`
	Team2   struct{ TeamName, ShortName string } `json:"team2"`
	Results []struct {
		Kind string `json:"resultTypeKind"`
		P1   int    `json:"pointsTeam1"`
		P2   int    `json:"pointsTeam2"`
	} `json:"matchResults"`
	Location *struct {
		City    string `json:"locationCity"`
		Stadium string `json:"locationStadium"`
	} `json:"location"`
}

func (m personalLigaMatch) has(team string) bool {
	team = strings.ToLower(team)
	for _, n := range []string{m.Team1.TeamName, m.Team1.ShortName, m.Team2.TeamName, m.Team2.ShortName} {
		if n != "" && strings.Contains(strings.ToLower(n), team) {
			return true
		}
	}
	return false
}

func (s *Server) personalFootball(ctx context.Context, league, team string, matchday, season int, english bool) (string, error) {
	league = strings.ToLower(strings.TrimSpace(league))
	if league == "" {
		league = "bl1"
	}
	if !personalLeagueCode.MatchString(league) {
		return "", errors.New("league: a shortcut such as bl1, bl2, bl3 or dfb")
	}
	team = strings.TrimSpace(team)
	base := s.personalFacts().Liga
	get := func(day int) ([]personalLigaMatch, error) {
		var list []personalLigaMatch
		address := base + "/getmatchdata/" + league
		if day > 0 {
			sn := season
			if sn == 0 {
				sn = personalSeasonOf(time.Now().In(s.personalZone()))
			}
			address += "/" + strconv.Itoa(sn) + "/" + strconv.Itoa(day)
		}
		err := s.personalFactsGet(ctx, address, &list)
		return list, err
	}
	list, err := get(matchday)
	if err != nil {
		return "", err
	}
	zone := s.personalZone()
	// 1.57 (PLAN §144, owner: the next Bayern match "stimmt nicht", the
	// model took a later matchday and swapped home and away): for a club
	// the tool works out its last and its next match itself, from the
	// current matchday on, whatever matchday the model asked for.
	var last, next *personalLigaMatch
	if team != "" && season == 0 {
		current := list
		if matchday != 0 {
			current, _ = get(0)
		}
		if len(current) > 0 {
			order := current[0].Group.Order
			day := current
			for step := 0; step <= 3 && next == nil; step++ {
				if step > 0 {
					if day, err = get(order + step); err != nil {
						break
					}
				}
				for i := range day {
					if !day[i].has(team) {
						continue
					}
					if day[i].Finished {
						m := day[i]
						last = &m
					} else if next == nil {
						m := day[i]
						next = &m
					}
				}
			}
			if last == nil && order > 1 {
				if before, err := get(order - 1); err == nil {
					for i := range before {
						if before[i].has(team) && before[i].Finished {
							m := before[i]
							last = &m
						}
					}
				}
			}
		}
	}
	entry := func(m personalLigaMatch) map[string]any {
		e := map[string]any{"home": m.Team1.TeamName, "away": m.Team2.TeamName, "matchday": m.Group.Name, "finished": m.Finished}
		if team != "" {
			own, other := m.Team1.TeamName, m.Team2.TeamName
			venue := pick(english, "Heim", "home")
			if !(personalLigaMatch{Team1: m.Team1}).has(team) {
				own, other = other, own
				venue = pick(english, "Auswärts", "away")
			}
			e["team"], e["opponent"], e["venue"] = own, other, venue
		}
		if t, err := time.Parse(time.RFC3339, m.DateUTC); err == nil {
			t = t.In(zone)
			e["date"] = personalWeekday(t, english) + ", " + t.Format("02.01.2006")
			e["kickoff"] = t.Format("15:04") + pick(english, " Uhr", "")
		}
		for _, r := range m.Results {
			if r.Kind == "After90Minutes" || r.Kind == "AfterOvertime" || r.Kind == "AfterPenalty" {
				e["result"] = fmt.Sprintf("%d:%d", r.P1, r.P2)
			} else if r.Kind == "HalfTime" && e["result"] == nil {
				e["halftime"] = fmt.Sprintf("%d:%d", r.P1, r.P2)
			}
		}
		if m.Location != nil && m.Location.Stadium != "" {
			e["stadium"] = strings.TrimSpace(m.Location.Stadium + ", " + m.Location.City)
		}
		return e
	}
	var matches []map[string]any
	for _, m := range list {
		if team != "" && !m.has(team) {
			continue
		}
		matches = append(matches, entry(m))
	}
	name := personalLeagues[league]
	if name == "" && len(list) > 0 {
		name = list[0].League
	}
	now := time.Now().In(zone)
	out := map[string]any{"league": name, "today": personalWeekday(now, english) + ", " + now.Format("02.01.2006"),
		"timezone": zone.String(), "matches": matches, "source": "OpenLigaDB (openligadb.de)",
		"note": "Anstoßzeiten sind schon in der Zone des NAS. Nenne sie wörtlich, rechne nichts um."}
	if next != nil {
		out["next_match"] = entry(*next)
	}
	if last != nil {
		out["last_match"] = entry(*last)
	}
	if next != nil || last != nil {
		out["note"] = "Anstoßzeiten sind schon in der Zone des NAS. Für das nächste oder letzte Spiel next_match bzw. last_match wörtlich nehmen (Datum, Uhrzeit, Gegner, Heim/Auswärts aus Sicht von team), nichts umrechnen, keinen anderen Spieltag wählen."
	}
	if len(matches) == 0 && next == nil && last == nil {
		out["note"] = "Kein passendes Spiel gefunden. Sag das, erfinde keines."
	}
	data, err := json.Marshal(out)
	return string(data), err
}

// personalSeasonOf is the season a date belongs to: from July on the new.
func personalSeasonOf(t time.Time) int {
	if t.Month() >= time.July {
		return t.Year()
	}
	return t.Year() - 1
}

func (s *Server) personalFactsModelTools() []*personalModelTool {
	return []*personalModelTool{
		{Name: "weather", Cap: "web.weather", Area: "weather", Web: true, Description: personalToolDE["weather"],
			Params: schema(map[string]any{
				"place":   map[string]any{"type": "string", "minLength": 2, "maxLength": 120, "description": "Postcode or place, as the person named it; \"Ort, Bundesland\" when there are several."},
				"country": map[string]any{"type": "string", "maxLength": 2, "description": "Country code, DE by default."},
				"days":    map[string]any{"type": "integer", "minimum": 1, "maximum": 7, "description": "Days ahead, 3 by default."},
			}, "place"),
			read: func(ctx context.Context, u auth.User, args json.RawMessage) (string, error) {
				var a struct {
					Place, Country string
					Days           int
				}
				if err := toolcatalog.DecodeArgs(args, &a); err != nil {
					return "", err
				}
				if a.Days == 0 {
					a.Days = 3
				}
				return s.personalWeather(ctx, a.Place, a.Country, a.Days, false)
			}},
		{Name: "football", Cap: "web.football", Area: "sport", Web: true, Description: personalToolDE["football"],
			Params: schema(map[string]any{
				"league":   map[string]any{"type": "string", "maxLength": 16, "description": "bl1 (1. Bundesliga, default), bl2, bl3, dfb (DFB-Pokal)."},
				"team":     map[string]any{"type": "string", "maxLength": 60, "description": "Part of a team name, e.g. Bremen."},
				"matchday": map[string]any{"type": "integer", "minimum": 1, "maximum": 50, "description": "A matchday; the current one when left out."},
				"season":   map[string]any{"type": "integer", "minimum": 2000, "maximum": 2100, "description": "Year the season starts."},
			}),
			read: func(ctx context.Context, u auth.User, args json.RawMessage) (string, error) {
				var a struct {
					League, Team     string
					Matchday, Season int
				}
				if err := toolcatalog.DecodeArgs(args, &a); err != nil {
					return "", err
				}
				return s.personalFootball(ctx, a.League, a.Team, a.Matchday, a.Season, false)
			}},
	}
}
