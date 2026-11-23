package simgrid_test

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"

	"github.com/geofffranks/rookies-bot/config"
	"github.com/geofffranks/rookies-bot/simgrid"
	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
)

func newTestClient(server *httptest.Server) *simgrid.SimGridClient {
	c := simgrid.NewClient("test-token")
	c.BaseURL = server.URL
	return c
}

var _ = Describe("SimGridClient", func() {
	var (
		server *httptest.Server
		client *simgrid.SimGridClient
		mux    *http.ServeMux
	)

	BeforeEach(func() {
		mux = http.NewServeMux()
		server = httptest.NewServer(mux)
		client = newTestClient(server)
	})

	AfterEach(func() {
		server.Close()
	})

	Describe("GetEntriesForChampionship", func() {
		It("returns parsed entries on success", func() {
			mux.HandleFunc("/championships/champ1/entrylist", func(w http.ResponseWriter, r *http.Request) {
				Expect(r.Header.Get("Authorization")).To(Equal("Bearer test-token"))
				Expect(r.URL.Query().Get("format")).To(Equal("json"))
				w.Header().Set("Content-Type", "application/json")
				json.NewEncoder(w).Encode(simgrid.EntryListResp{
					Entries: []simgrid.Entry{
						{
							CarNumber: 42,
							Drivers: []simgrid.Driver{
								{FirstName: "Max", LastName: "V", PlayerID: "S111"},
							},
						},
					},
				})
			})

			entries, err := client.GetEntriesForChampionship("champ1")
			Expect(err).NotTo(HaveOccurred())
			Expect(entries).To(HaveLen(1))
			Expect(entries[0].CarNumber).To(Equal(42))
			Expect(entries[0].Drivers[0].FirstName).To(Equal("Max"))
		})

		It("returns an error when server responds with 4xx", func() {
			mux.HandleFunc("/championships/champ1/entrylist", func(w http.ResponseWriter, r *http.Request) {
				http.Error(w, "not found", http.StatusNotFound)
			})
			_, err := client.GetEntriesForChampionship("champ1")
			Expect(err).To(HaveOccurred())
			Expect(err.Error()).To(ContainSubstring("HTTP request failure"))
		})

		It("returns an error on malformed JSON", func() {
			mux.HandleFunc("/championships/champ1/entrylist", func(w http.ResponseWriter, r *http.Request) {
				w.Write([]byte("}{not json"))
			})
			_, err := client.GetEntriesForChampionship("champ1")
			Expect(err).To(HaveOccurred())
		})
	})

	Describe("UsersForChampionship", func() {
		It("returns parsed users on success", func() {
			mux.HandleFunc("/championships/champ1/participating_users", func(w http.ResponseWriter, r *http.Request) {
				w.Header().Set("Content-Type", "application/json")
				_, _ = w.Write([]byte(`{"data":[{"first_name":"Lewis","last_name":"H","steam64_id":"9999","username":"lewis"}]}`))
			})

			users, err := client.UsersForChampionship("champ1")
			Expect(err).NotTo(HaveOccurred())
			Expect(users).To(HaveLen(1))
			Expect(users[0].FirstName).To(Equal("Lewis"))
			Expect(users[0].DiscordHandle).To(Equal("lewis"))
		})

		It("returns an error when server responds with 5xx", func() {
			mux.HandleFunc("/championships/champ1/participating_users", func(w http.ResponseWriter, r *http.Request) {
				http.Error(w, "server error", http.StatusInternalServerError)
			})
			_, err := client.UsersForChampionship("champ1")
			Expect(err).To(HaveOccurred())
			Expect(err.Error()).To(ContainSubstring("HTTP request failure"))
		})

		It("returns error when server returns 200 with non-JSON body", func() {
			mux.HandleFunc("/championships/champ1/participating_users", func(w http.ResponseWriter, r *http.Request) {
				w.WriteHeader(http.StatusOK)
				_, _ = w.Write([]byte(`}{not json at all`))
			})

			_, err := client.UsersForChampionship("champ1")
			Expect(err).To(HaveOccurred())
		})
	})

	Describe("GetNextRound", func() {
		It("returns the track for the next race when it exists", func() {
			mux.HandleFunc("/championships/champ1", func(w http.ResponseWriter, r *http.Request) {
				w.Header().Set("Content-Type", "application/json")
				json.NewEncoder(w).Encode(simgrid.Championship{
					Races: []simgrid.Race{
						{Track: simgrid.Track{Name: "Spa"}},
						{Track: simgrid.Track{Name: "Monza"}},
						{Track: simgrid.Track{Name: "Silverstone"}},
					},
				})
			})
			prev := config.Round{Number: 2}
			next, err := client.GetNextRound("champ1", prev)
			Expect(err).NotTo(HaveOccurred())
			Expect(next.Number).To(Equal(3))
			Expect(next.Track).To(Equal("Silverstone"))
		})

		It("returns an empty track when the race list is exhausted", func() {
			mux.HandleFunc("/championships/champ1", func(w http.ResponseWriter, r *http.Request) {
				w.Header().Set("Content-Type", "application/json")
				json.NewEncoder(w).Encode(simgrid.Championship{
					Races: []simgrid.Race{
						{Track: simgrid.Track{Name: "Spa"}},
					},
				})
			})
			prev := config.Round{Number: 1}
			next, err := client.GetNextRound("champ1", prev)
			Expect(err).NotTo(HaveOccurred())
			Expect(next.Number).To(Equal(2))
			Expect(next.Track).To(Equal(""))
		})

		It("returns an error on HTTP failure", func() {
			mux.HandleFunc("/championships/champ1", func(w http.ResponseWriter, r *http.Request) {
				http.Error(w, "forbidden", http.StatusForbidden)
			})
			_, err := client.GetNextRound("champ1", config.Round{Number: 1})
			Expect(err).To(HaveOccurred())
		})
	})

	Describe("ListUpcomingChampionships", func() {
		It("returns the parsed list of id/name items", func() {
			mux.HandleFunc("/championships", func(w http.ResponseWriter, r *http.Request) {
				Expect(r.URL.Query().Get("status")).To(Equal("upcoming"))
				Expect(r.URL.Query().Get("races_count")).To(Equal("full_championships"))
				Expect(r.URL.Query().Get("limit")).To(Equal("100"))
				w.Header().Set("Content-Type", "application/json")
				_, _ = w.Write([]byte(`{"data":[{"id":24877,"name":"GT4 Rookies - Summer"},{"id":24879,"name":"Multiclass Open - Summer"}],"pagination":{"limit":100,"offset":0}}`))
			})

			items, err := client.ListUpcomingChampionships()
			Expect(err).NotTo(HaveOccurred())
			Expect(items).To(HaveLen(2))
			Expect(items[0].ID).To(Equal(24877))
			Expect(items[0].Name).To(Equal("GT4 Rookies - Summer"))
		})

		It("returns an error on HTTP failure", func() {
			mux.HandleFunc("/championships", func(w http.ResponseWriter, r *http.Request) {
				http.Error(w, "boom", http.StatusInternalServerError)
			})
			_, err := client.ListUpcomingChampionships()
			Expect(err).To(HaveOccurred())
		})
	})

	Describe("GetChampionship", func() {
		It("returns the parsed detail including host and start date", func() {
			mux.HandleFunc("/championships/24877", func(w http.ResponseWriter, r *http.Request) {
				w.Header().Set("Content-Type", "application/json")
				_, _ = w.Write([]byte(`{"id":24877,"name":"GT4 Rookies - Summer","host_name":"TRACKILICIOUS","start_date":"2026-06-08T23:45:00.000Z","races":[{"track":{"name":"Misano"}}]}`))
			})

			champ, err := client.GetChampionship("24877")
			Expect(err).NotTo(HaveOccurred())
			Expect(champ.ID).To(Equal(24877))
			Expect(champ.Name).To(Equal("GT4 Rookies - Summer"))
			Expect(champ.HostName).To(Equal("TRACKILICIOUS"))
			Expect(champ.Races[0].Track.Name).To(Equal("Misano"))
		})

		It("returns an error on HTTP failure", func() {
			mux.HandleFunc("/championships/24877", func(w http.ResponseWriter, r *http.Request) {
				http.Error(w, "boom", http.StatusInternalServerError)
			})
			_, err := client.GetChampionship("24877")
			Expect(err).To(HaveOccurred())
		})
	})

	Describe("Championship.StartYear", func() {
		It("parses the RFC3339 start date into a year", func() {
			champ := simgrid.Championship{StartDate: "2026-06-08T23:45:00.000Z"}
			year, err := champ.StartYear()
			Expect(err).NotTo(HaveOccurred())
			Expect(year).To(Equal(2026))
		})

		It("returns an error for an unparseable start date", func() {
			champ := simgrid.Championship{StartDate: "not-a-date"}
			_, err := champ.StartYear()
			Expect(err).To(HaveOccurred())
		})
	})

	Describe("registration-based driver lookup", func() {
		It("resolves #27 without a server entry list", func() {
			mux.HandleFunc("/championships/champ1/participating_users", func(w http.ResponseWriter, r *http.Request) {
				_, _ = w.Write([]byte(`{"data":[{"user_id":123,"first_name":"Casey","last_name":"Driver","username":"caseyd"}],"pagination":null}`))
			})
			mux.HandleFunc("/championships/champ1/registrations", func(w http.ResponseWriter, r *http.Request) {
				_, _ = w.Write([]byte(`{"data":[{"user_id":123,"car_number":27}],"pagination":null}`))
			})
			lookup, err := client.BuildDriverLookup("champ1")
			Expect(err).NotTo(HaveOccurred())
			Expect(lookup).To(HaveLen(1))
			Expect(lookup[27].FirstName).To(Equal("Casey"))
			Expect(lookup[27].LastName).To(Equal("Driver"))
			Expect(lookup[27].DiscordHandle).To(Equal("caseyd"))
		})
	})

	Describe("BuildDriverLookup", func() {
		const users = `{"data":[{"user_id":1,"username":"one"},{"user_id":2,"username":"two"}]}`
		serveRoster := func(participants, registrations string) {
			mux.HandleFunc("/championships/champ1/participating_users", func(w http.ResponseWriter, _ *http.Request) {
				_, _ = w.Write([]byte(participants))
			})
			mux.HandleFunc("/championships/champ1/registrations", func(w http.ResponseWriter, _ *http.Request) {
				_, _ = w.Write([]byte(registrations))
			})
		}

		DescribeTable("does not synthesize car numbers", func(registrations string) {
			serveRoster(users, registrations)
			lookup, err := client.BuildDriverLookup("champ1")
			Expect(err).NotTo(HaveOccurred())
			Expect(lookup).To(BeEmpty())
		},
			Entry("empty registration roster", `{"data":[]}`),
			Entry("missing and null numbers", `{"data":[{"user_id":1},{"user_id":2,"car_number":null}]}`),
		)

		It("resolves explicitly registered zero and allows identical repeats", func() {
			serveRoster(`{"data":[{"user_id":1,"username":"one"},{"user_id":1,"username":"one"}]}`,
				`{"data":[{"user_id":1,"car_number":0},{"user_id":1,"car_number":0}]}`)
			lookup, err := client.BuildDriverLookup("champ1")
			Expect(err).NotTo(HaveOccurred())
			Expect(lookup).To(HaveLen(1))
			Expect(lookup[0].DiscordHandle).To(Equal("one"))
		})

		DescribeTable("rejects unusable roster data", func(participants, registrations, message string) {
			serveRoster(participants, registrations)
			lookup, err := client.BuildDriverLookup("champ1")
			Expect(err).To(MatchError(ContainSubstring(message)))
			Expect(lookup).To(BeNil())
		},
			Entry("ambiguous number", users, `{"data":[{"user_id":1,"car_number":27},{"user_id":2,"car_number":27}]}`, "car #27 is registered to multiple users"),
			Entry("unjoinable user", users, `{"data":[{"user_id":999,"car_number":27}]}`, "car #27 has no matching participating user"),
			Entry("no display identity", `{"data":[{"user_id":1}]}`, `{"data":[{"user_id":1,"car_number":27}]}`, "car #27 has no participating user name or Discord handle"),
			Entry("missing user ID", users, `{"data":[{"car_number":27}]}`, "car #27 has no matching participating user"),
			Entry("conflicting participant records", `{"data":[{"user_id":1,"username":"one"},{"user_id":1,"username":"other"}]}`, `{"data":[{"user_id":1,"car_number":27}]}`, "car #27 has conflicting participating user records"),
			Entry("missing data", `{}`, `{"data":[]}`, "participating_users: invalid roster response"),
			Entry("null data", users, `{"data":null}`, "registrations: invalid roster response"),
			Entry("non-array data", users, `{"data":{}}`, "registrations: invalid roster response"),
			Entry("null registration row", users, `{"data":[{"user_id":1,"car_number":27},null],"pagination":{"offset":0,"total_count":2}}`, "registrations: invalid roster response"),
			Entry("null participant row", `{"data":[null]}`, `{"data":[]}`, "participating_users: invalid roster response"),
			Entry("incomplete participants", `{"data":[{"user_id":1}],"pagination":{"offset":0,"limit":1,"total_count":2}}`, `{"data":[]}`, "participating_users: incomplete paginated roster"),
			Entry("incomplete registrations", users, `{"data":[{"user_id":1,"car_number":27}],"pagination":{"offset":0,"limit":1,"total_count":2}}`, "registrations: incomplete paginated roster"),
		)

		It("returns an error when the user API fails", func() {
			mux2 := http.NewServeMux()
			mux2.HandleFunc("/championships/champ1/participating_users", func(w http.ResponseWriter, r *http.Request) {
				http.Error(w, "unauthorized", http.StatusUnauthorized)
			})
			failServer := httptest.NewServer(mux2)
			defer failServer.Close()
			failClient := simgrid.NewClient("token")
			failClient.BaseURL = failServer.URL
			_, err := failClient.BuildDriverLookup("champ1")
			Expect(err).To(HaveOccurred())
			Expect(err.Error()).To(ContainSubstring("HTTP request failure"))
		})
	})

	Describe("FindSeasonChampionship", func() {
		BeforeEach(func() {
			mux.HandleFunc("/championships", func(w http.ResponseWriter, r *http.Request) {
				w.Header().Set("Content-Type", "application/json")
				_, _ = w.Write([]byte(`{"data":[
					{"id":1,"name":"TRACKILICIOUS - GT3 - Summer Sprint Series"},
					{"id":2,"name":"GT4 Rookies - Summer"},
					{"id":3,"name":"GT4 Rookies - Winter"},
					{"id":4,"name":"Some Other Org Rookies - Summer"}
				],"pagination":{"limit":100,"offset":0}}`))
			})
			mux.HandleFunc("/championships/2", func(w http.ResponseWriter, r *http.Request) {
				_, _ = w.Write([]byte(`{"id":2,"name":"GT4 Rookies - Summer","host_name":"TRACKILICIOUS","start_date":"2026-06-08T00:00:00.000Z","races":[{"track":{"name":"Misano"}}]}`))
			})
			mux.HandleFunc("/championships/3", func(w http.ResponseWriter, r *http.Request) {
				_, _ = w.Write([]byte(`{"id":3,"name":"GT4 Rookies - Winter","host_name":"TRACKILICIOUS","start_date":"2026-12-01T00:00:00.000Z","races":[{"track":{"name":"Bathurst"}}]}`))
			})
			mux.HandleFunc("/championships/4", func(w http.ResponseWriter, r *http.Request) {
				_, _ = w.Write([]byte(`{"id":4,"name":"Some Other Org Rookies - Summer","host_name":"SOMEONE ELSE","start_date":"2026-06-08T00:00:00.000Z","races":[{"track":{"name":"Spa"}}]}`))
			})
		})

		It("returns the single trackilicious Rookies championship matching the term", func() {
			champ, err := client.FindSeasonChampionship("TRACKILICIOUS", "Summer")
			Expect(err).NotTo(HaveOccurred())
			Expect(champ.ID).To(Equal(2))
			Expect(champ.Name).To(Equal("GT4 Rookies - Summer"))
			Expect(champ.Races[0].Track.Name).To(Equal("Misano"))
		})

		It("ignores non-Rookies events and other hosts (host match is case-insensitive)", func() {
			champ, err := client.FindSeasonChampionship("trackilicious", "Winter")
			Expect(err).NotTo(HaveOccurred())
			Expect(champ.ID).To(Equal(3))
		})

		It("returns an error when no championship matches the term", func() {
			_, err := client.FindSeasonChampionship("TRACKILICIOUS", "Spring")
			Expect(err).To(HaveOccurred())
			Expect(err.Error()).To(ContainSubstring("no upcoming"))
			Expect(err.Error()).To(ContainSubstring("Spring"))
		})
	})

	Describe("FindSeasonChampionship with multiple matches", func() {
		It("returns an error listing the ambiguous matches", func() {
			mux.HandleFunc("/championships", func(w http.ResponseWriter, r *http.Request) {
				_, _ = w.Write([]byte(`{"data":[{"id":10,"name":"GT4 Rookies - Summer A"},{"id":11,"name":"GT4 Rookies - Summer B"}],"pagination":{"limit":100,"offset":0}}`))
			})
			mux.HandleFunc("/championships/10", func(w http.ResponseWriter, r *http.Request) {
				_, _ = w.Write([]byte(`{"id":10,"name":"GT4 Rookies - Summer A","host_name":"TRACKILICIOUS","start_date":"2026-06-08T00:00:00.000Z","races":[]}`))
			})
			mux.HandleFunc("/championships/11", func(w http.ResponseWriter, r *http.Request) {
				_, _ = w.Write([]byte(`{"id":11,"name":"GT4 Rookies - Summer B","host_name":"TRACKILICIOUS","start_date":"2026-06-08T00:00:00.000Z","races":[]}`))
			})

			_, err := client.FindSeasonChampionship("TRACKILICIOUS", "Summer")
			Expect(err).To(HaveOccurred())
			Expect(err.Error()).To(ContainSubstring("multiple"))
		})
	})
})

var _ simgrid.EntryListResp
var _ simgrid.Entry
var _ simgrid.Driver
var _ simgrid.User
var _ simgrid.Race
var _ simgrid.Track
var _ simgrid.Championship

var _ = fmt.Sprintf
