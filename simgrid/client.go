package simgrid

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/geofffranks/rookies-bot/config"
	"github.com/geofffranks/rookies-bot/models"
)

type SimGridClient struct {
	token      string
	httpClient *http.Client
	BaseURL    string
}

func NewClient(apitoken string) *SimGridClient {
	return &SimGridClient{
		token:      apitoken,
		httpClient: &http.Client{},
		BaseURL:    "https://www.thesimgrid.com/api/v1",
	}
}

type EntryListResp struct {
	Entries []Entry `json:"entries"`
}

type Entry struct {
	Drivers   []Driver `json:"drivers"`
	CarNumber int      `json:"raceNumber"`
}

type Driver struct {
	FirstName string `json:"firstName"`
	LastName  string `json:"lastName"`
	PlayerID  string `json:"playerID"`
}

type Race struct {
	Track Track `json:"track"`
}

type Track struct {
	Name string `json:"name"`
}

type Championship struct {
	ID        int    `json:"id"`
	Name      string `json:"name"`
	HostName  string `json:"host_name"`
	StartDate string `json:"start_date"`
	Races     []Race `json:"races"`
}

// StartYear parses the championship's RFC3339 start_date and returns its year.
func (c *Championship) StartYear() (int, error) {
	t, err := time.Parse(time.RFC3339, c.StartDate)
	if err != nil {
		return 0, fmt.Errorf("could not parse championship start date %q: %w", c.StartDate, err)
	}
	return t.Year(), nil
}

// ChampionshipListItem is a single entry in the championships index response,
// which carries only id and name.
type ChampionshipListItem struct {
	ID   int    `json:"id"`
	Name string `json:"name"`
}

// championshipsIndexResp is the {"data": [...], "pagination": {...}} envelope
// the championships index endpoint wraps its list in.
type championshipsIndexResp struct {
	Data []ChampionshipListItem `json:"data"`
}

type User struct {
	ID            int64  `json:"user_id"`
	FirstName     string `json:"first_name"`
	LastName      string `json:"last_name"`
	SteamID       string `json:"steam64_id"`
	DiscordHandle string `json:"username"`
	CarNumber     int
}

type registration struct {
	UserID    int64 `json:"user_id"`
	CarNumber *int  `json:"car_number"`
}

func (sgc *SimGridClient) GetEntriesForChampionship(id string) ([]Entry, error) {
	resp, err := sgc.makeRequest("GET", fmt.Sprintf("/championships/%s/entrylist?format=json", id))
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()

	data, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, err
	}

	var elr EntryListResp
	err = json.Unmarshal(data, &elr)
	if err != nil {
		return nil, err
	}

	return elr.Entries, nil
}

func (sgc *SimGridClient) UsersForChampionship(id string) ([]User, error) {
	return championshipRoster[User](sgc, id, "participating_users")
}

func championshipRoster[T any](sgc *SimGridClient, id, endpoint string) ([]T, error) {
	path := fmt.Sprintf("/championships/%s/%s", id, endpoint)
	resp, err := sgc.makeRequest("GET", path)
	if resp != nil {
		defer resp.Body.Close()
	}
	if err != nil {
		return nil, fmt.Errorf("SimGrid %s: %w", path, err)
	}
	data, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, fmt.Errorf("read SimGrid %s: %w", path, err)
	}
	var body struct {
		Data       []*T `json:"data"`
		Pagination *struct {
			Offset     int `json:"offset"`
			TotalCount int `json:"total_count"`
		} `json:"pagination"`
	}
	if err := json.Unmarshal(data, &body); err != nil || body.Data == nil {
		return nil, fmt.Errorf("SimGrid %s: invalid roster response (expected a data array)", path)
	}
	if p := body.Pagination; p != nil && (p.Offset != 0 || p.TotalCount > len(body.Data)) {
		return nil, fmt.Errorf("SimGrid %s: incomplete paginated roster", path)
	}
	rows := make([]T, 0, len(body.Data))
	for _, row := range body.Data {
		if row == nil {
			return nil, fmt.Errorf("SimGrid %s: invalid roster response (null data row)", path)
		}
		rows = append(rows, *row)
	}
	return rows, nil
}

// ListUpcomingChampionships returns all upcoming multi-race championships
// (id + name only). The index is paginated (default limit 10), so request a
// large page instead of silently missing championships beyond page 1.
func (sgc *SimGridClient) ListUpcomingChampionships() ([]ChampionshipListItem, error) {
	resp, err := sgc.makeRequest("GET", "/championships?status=upcoming&races_count=full_championships&limit=100")
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()

	data, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, err
	}

	var body championshipsIndexResp
	if err := json.Unmarshal(data, &body); err != nil {
		return nil, err
	}
	return body.Data, nil
}

// GetChampionship returns the full detail for a single championship.
func (sgc *SimGridClient) GetChampionship(id string) (*Championship, error) {
	resp, err := sgc.makeRequest("GET", fmt.Sprintf("/championships/%s", id))
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()

	data, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, err
	}

	var champ Championship
	if err := json.Unmarshal(data, &champ); err != nil {
		return nil, err
	}
	return &champ, nil
}

// FindSeasonChampionship finds the single upcoming championship hosted by host
// whose name contains both "rookies" and the given season term. Candidates are
// pre-filtered by name from the cheap index call, then confirmed against the
// detail endpoint's host_name. Returns an error when zero or more than one
// championship matches.
func (sgc *SimGridClient) FindSeasonChampionship(host, term string) (*Championship, error) {
	items, err := sgc.ListUpcomingChampionships()
	if err != nil {
		return nil, fmt.Errorf("failed listing upcoming championships: %w", err)
	}

	lowerTerm := strings.ToLower(term)
	var matches []*Championship
	for _, item := range items {
		lowerName := strings.ToLower(item.Name)
		if !strings.Contains(lowerName, "rookies") || !strings.Contains(lowerName, lowerTerm) {
			continue
		}
		champ, err := sgc.GetChampionship(strconv.Itoa(item.ID))
		if err != nil {
			return nil, fmt.Errorf("failed fetching championship %d: %w", item.ID, err)
		}
		if strings.EqualFold(champ.HostName, host) {
			matches = append(matches, champ)
		}
	}

	switch len(matches) {
	case 0:
		return nil, fmt.Errorf("no upcoming %s Rookies championship matching season %q found", host, term)
	case 1:
		return matches[0], nil
	default:
		names := make([]string, 0, len(matches))
		for _, m := range matches {
			names = append(names, fmt.Sprintf("%q (#%d)", m.Name, m.ID))
		}
		return nil, fmt.Errorf("multiple upcoming %s Rookies championships match season %q: %s", host, term, strings.Join(names, ", "))
	}
}

func (sgc *SimGridClient) GetNextRound(id string, prev config.Round) (*config.Round, error) {
	championship, err := sgc.GetChampionship(id)
	if err != nil {
		return nil, err
	}

	nextRoundNum := prev.Number + 1
	nextTrack := ""
	if len(championship.Races) >= nextRoundNum {
		nextTrack = championship.Races[nextRoundNum-1].Track.Name
	}

	return &config.Round{Number: nextRoundNum, Track: nextTrack}, nil
}

func (sgc *SimGridClient) BuildDriverLookup(id string) (models.DriverLookup, error) {
	users, err := sgc.UsersForChampionship(id)
	if err != nil {
		return nil, err
	}
	registrations, err := championshipRoster[registration](sgc, id, "registrations")
	if err != nil {
		return nil, err
	}

	participants := make(map[int64]models.Driver, len(users))
	conflicts := map[int64]bool{}
	for _, user := range users {
		driver := models.Driver{FirstName: user.FirstName, LastName: user.LastName, DiscordHandle: user.DiscordHandle}
		if previous, exists := participants[user.ID]; exists && previous != driver {
			conflicts[user.ID] = true
		}
		participants[user.ID] = driver
	}

	lookup := models.DriverLookup{}
	owners := map[int]int64{}
	for _, registration := range registrations {
		if registration.CarNumber == nil {
			continue
		}
		number := *registration.CarNumber
		driver, exists := participants[registration.UserID]
		switch {
		case registration.UserID <= 0 || !exists:
			return nil, fmt.Errorf("SimGrid championship %s: registration for car #%d has no matching participating user", id, number)
		case conflicts[registration.UserID]:
			return nil, fmt.Errorf("SimGrid championship %s: car #%d has conflicting participating user records", id, number)
		case strings.TrimSpace(driver.FirstName+driver.LastName+driver.DiscordHandle) == "":
			return nil, fmt.Errorf("SimGrid championship %s: car #%d has no participating user name or Discord handle", id, number)
		}
		if previous, exists := owners[number]; exists && previous != registration.UserID {
			return nil, fmt.Errorf("SimGrid championship %s: car #%d is registered to multiple users", id, number)
		}
		owners[number] = registration.UserID
		driver.CarNumber = number
		lookup[number] = driver
	}
	return lookup, nil
}

func (sgc *SimGridClient) makeRequest(method, url string) (*http.Response, error) {
	toReq := fmt.Sprintf("%s%s", sgc.BaseURL, url)
	req, err := http.NewRequest(method, toReq, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Accept", "application/json")
	req.Header.Set("Authorization", fmt.Sprintf("Bearer %s", sgc.token))

	resp, err := sgc.httpClient.Do(req)
	if err != nil {
		return nil, err
	}
	if resp.StatusCode >= 400 {
		return resp, fmt.Errorf("HTTP request failure: %s", resp.Status)
	}
	return resp, nil
}
