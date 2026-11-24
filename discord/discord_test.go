package discord_test

import (
	"encoding/json"
	"fmt"
	"strings"
	"time"

	dgo "github.com/disgoorg/disgo/discord"
	"github.com/disgoorg/disgo/rest"
	"github.com/disgoorg/snowflake/v2"
	"github.com/geofffranks/rookies-bot/config"
	"github.com/geofffranks/rookies-bot/discord"
	"github.com/geofffranks/rookies-bot/discord/fakes"
	"github.com/geofffranks/rookies-bot/models"
	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
)

// newGuildTextChannel is a helper to create a GuildTextChannel from JSON for testing.
func newGuildTextChannel(id, guildID snowflake.ID) dgo.GuildTextChannel {
	var ch dgo.GuildTextChannel
	data := map[string]interface{}{
		"id":       id,
		"type":     dgo.ChannelTypeGuildText,
		"guild_id": guildID,
		"name":     "test-channel",
	}
	jsonData, _ := json.Marshal(data)
	json.Unmarshal(jsonData, &ch)
	return ch
}

func newTestClient(restClient discord.BotRestClient, conf *config.Config) *discord.DiscordClient {
	return discord.NewTestDiscordClient(restClient, snowflake.ID(12345), conf, nil)
}

var _ = Describe("Repin", func() {
	var (
		fakeRest *fakes.FakeBotRestClient
		conf     *config.Config
		dc       *discord.DiscordClient
	)

	BeforeEach(func() {
		fakeRest = new(fakes.FakeBotRestClient)
		conf = &config.Config{
			BotConfig: config.BotConfig{
				DiscordChannelId:         snowflake.ID(111),
				DiscordBriefingChannelId: snowflake.ID(222),
				DiscordRoleName:          "Rookies",
			},
		}
		dc = newTestClient(fakeRest, conf)
	})

	It("unpins the bot's old messages and pins the new one", func() {
		botAppID := snowflake.ID(12345)
		oldMsgID := snowflake.ID(99)
		newMsgID := snowflake.ID(100)

		fakeRest.GetChannelPinsReturns(&dgo.ChannelPins{Items: []dgo.MessagePin{
			{Message: dgo.Message{ID: oldMsgID, Author: dgo.User{ID: botAppID}}},
		}}, nil)
		fakeRest.UnpinMessageReturns(nil)
		fakeRest.PinMessageReturns(nil)

		newMsg := &dgo.Message{ID: newMsgID}
		err := dc.Repin(newMsg)
		Expect(err).NotTo(HaveOccurred())

		Expect(fakeRest.UnpinMessageCallCount()).To(Equal(1))
		chanID, msgID, _ := fakeRest.UnpinMessageArgsForCall(0)
		Expect(chanID).To(Equal(snowflake.ID(111)))
		Expect(msgID).To(Equal(oldMsgID))

		Expect(fakeRest.PinMessageCallCount()).To(Equal(1))
		chanID, msgID, _ = fakeRest.PinMessageArgsForCall(0)
		Expect(chanID).To(Equal(snowflake.ID(111)))
		Expect(msgID).To(Equal(newMsgID))
	})

	It("does not unpin messages from other bots", func() {
		fakeRest2 := new(fakes.FakeBotRestClient)
		dc2 := newTestClient(fakeRest2, conf)
		otherBotID := snowflake.ID(99999)
		fakeRest2.GetChannelPinsReturns(&dgo.ChannelPins{Items: []dgo.MessagePin{
			{Message: dgo.Message{ID: snowflake.ID(55), Author: dgo.User{ID: otherBotID}}},
		}}, nil)

		err := dc2.Repin(&dgo.Message{ID: snowflake.ID(100)})
		Expect(err).NotTo(HaveOccurred())
		Expect(fakeRest2.UnpinMessageCallCount()).To(Equal(0))
	})

	It("returns an error when GetChannelPins fails", func() {
		fakeRest3 := new(fakes.FakeBotRestClient)
		dc3 := newTestClient(fakeRest3, conf)
		expectedErr := "test error"
		fakeRest3.GetChannelPinsReturns(nil, &errorMsg{msg: expectedErr})
		err := dc3.Repin(&dgo.Message{ID: snowflake.ID(1)})
		Expect(err).To(HaveOccurred())
	})

	It("returns an error when UnpinMessage fails", func() {
		fakeRest4 := new(fakes.FakeBotRestClient)
		dc4 := newTestClient(fakeRest4, conf)
		fakeRest4.GetChannelPinsReturns(&dgo.ChannelPins{Items: []dgo.MessagePin{
			{Message: dgo.Message{ID: snowflake.ID(55), Author: dgo.User{ID: snowflake.ID(12345)}}},
		}}, nil)
		fakeRest4.UnpinMessageReturns(&errorMsg{msg: "unpin failed"})
		err := dc4.Repin(&dgo.Message{ID: snowflake.ID(1)})
		Expect(err).To(HaveOccurred())
	})
})

var _ = Describe("BuildPenaltyMessage", func() {
	var (
		fakeRest  *fakes.FakeBotRestClient
		conf      *config.Config
		dc        *discord.DiscordClient
		callCount int
	)

	BeforeEach(func() {
		fakeRest = new(fakes.FakeBotRestClient)
		conf = &config.Config{
			BotConfig: config.BotConfig{
				DiscordChannelId:         snowflake.ID(111),
				DiscordBriefingChannelId: snowflake.ID(222),
				DiscordRoleName:          "Rookies",
			},
			RoundConfig: config.RoundConfig{
				NextRound:     config.Round{Number: 5, Track: "Monza"},
				PreviousRound: config.Round{Number: 4, Track: "Spa", PenaltyTrackerLink: "https://example.com/tracker"},
			},
		}
		dc = newTestClient(fakeRest, conf)

		// Stub GetChannel to return a GuildTextChannel (for guild ID lookup)
		fakeRest.GetChannelStub = func(channelID snowflake.ID, opts ...rest.RequestOpt) (dgo.Channel, error) {
			return newGuildTextChannel(channelID, snowflake.ID(777)), nil
		}
		// Stub GetMembers with pagination handling
		callCount = 0
		fakeRest.GetMembersStub = func(guildID snowflake.ID, limit int, after snowflake.ID, opts ...rest.RequestOpt) ([]dgo.Member, error) {
			callCount++
			if callCount == 1 {
				// First call returns one member
				return []dgo.Member{
					{User: dgo.User{ID: snowflake.ID(1001), Username: "maxv"}},
				}, nil
			}
			// Subsequent calls return empty to end pagination
			return []dgo.Member{}, nil
		}
	})

	It("includes 'None!' for categories with no penalties", func() {
		penalties := &models.Penalties{}
		msg, err := dc.BuildPenaltyMessage(penalties, &conf.RoundConfig)
		Expect(err).NotTo(HaveOccurred())
		Expect(msg.Content).To(ContainSubstring("None!"))
	})

	It("includes a mention for each penalized driver", func() {
		penalties := &models.Penalties{
			QualiBansR1: []models.Driver{
				{FirstName: "Max", LastName: "V", CarNumber: 42, DiscordHandle: "maxv"},
			},
		}
		msg, err := dc.BuildPenaltyMessage(penalties, &conf.RoundConfig)
		Expect(err).NotTo(HaveOccurred())
		Expect(msg.Content).To(ContainSubstring("<@"))
	})

	It("uses car number fallback when driver handle not found in guild", func() {
		fakeRest2 := new(fakes.FakeBotRestClient)
		fakeRest2.GetChannelStub = func(channelID snowflake.ID, opts ...rest.RequestOpt) (dgo.Channel, error) {
			return newGuildTextChannel(channelID, snowflake.ID(777)), nil
		}
		fakeRest2.GetMembersStub = func(guildID snowflake.ID, limit int, after snowflake.ID, opts ...rest.RequestOpt) ([]dgo.Member, error) {
			return []dgo.Member{}, nil
		}
		dc2 := newTestClient(fakeRest2, conf)
		penalties := &models.Penalties{
			QualiBansR1: []models.Driver{
				{FirstName: "Ghost", LastName: "Driver", CarNumber: 77, DiscordHandle: "notinguild"},
			},
		}
		msg, err := dc2.BuildPenaltyMessage(penalties, &conf.RoundConfig)
		Expect(err).NotTo(HaveOccurred())
		Expect(msg.Content).To(ContainSubstring("#77"))
		Expect(msg.Content).To(ContainSubstring("Ghost Driver"))
	})

	It("marks carried-over penalties as '(carried over)'", func() {
		fakeRest3 := new(fakes.FakeBotRestClient)
		fakeRest3.GetChannelStub = func(channelID snowflake.ID, opts ...rest.RequestOpt) (dgo.Channel, error) {
			return newGuildTextChannel(channelID, snowflake.ID(777)), nil
		}
		callCount3 := 0
		fakeRest3.GetMembersStub = func(guildID snowflake.ID, limit int, after snowflake.ID, opts ...rest.RequestOpt) ([]dgo.Member, error) {
			callCount3++
			if callCount3 == 1 {
				return []dgo.Member{
					{User: dgo.User{ID: snowflake.ID(1001), Username: "maxv"}},
				}, nil
			}
			return []dgo.Member{}, nil
		}
		dc3 := newTestClient(fakeRest3, conf)
		penalties := &models.Penalties{
			QualiBansR1CarriedOver: []models.Driver{
				{FirstName: "Max", LastName: "V", CarNumber: 42, DiscordHandle: "maxv"},
			},
		}
		msg, err := dc3.BuildPenaltyMessage(penalties, &conf.RoundConfig)
		Expect(err).NotTo(HaveOccurred())
		Expect(msg.Content).To(ContainSubstring("carried over"))
	})

	It("includes the round number in the header", func() {
		penalties := &models.Penalties{}
		msg, err := dc.BuildPenaltyMessage(penalties, &conf.RoundConfig)
		Expect(err).NotTo(HaveOccurred())
		Expect(msg.Content).To(ContainSubstring("Round 4"))
	})

	It("includes the next round track", func() {
		penalties := &models.Penalties{}
		msg, err := dc.BuildPenaltyMessage(penalties, &conf.RoundConfig)
		Expect(err).NotTo(HaveOccurred())
		Expect(msg.Content).To(ContainSubstring("Monza"))
	})

	It("includes the penalty tracker link", func() {
		penalties := &models.Penalties{}
		msg, err := dc.BuildPenaltyMessage(penalties, &conf.RoundConfig)
		Expect(err).NotTo(HaveOccurred())
		Expect(msg.Content).To(ContainSubstring("https://example.com/tracker"))
	})

	It("normalizes username by lowercasing and removing dots", func() {
		fakeRest4 := new(fakes.FakeBotRestClient)
		fakeRest4.GetChannelStub = func(channelID snowflake.ID, opts ...rest.RequestOpt) (dgo.Channel, error) {
			return newGuildTextChannel(channelID, snowflake.ID(777)), nil
		}
		callCount4 := 0
		fakeRest4.GetMembersStub = func(guildID snowflake.ID, limit int, after snowflake.ID, opts ...rest.RequestOpt) ([]dgo.Member, error) {
			callCount4++
			if callCount4 == 1 {
				// Username has uppercase and dots — should be normalized to "max.verstappen" -> "maxverstappen"
				return []dgo.Member{
					{User: dgo.User{ID: snowflake.ID(2001), Username: "Max.Verstappen"}},
				}, nil
			}
			return []dgo.Member{}, nil
		}
		dc4 := newTestClient(fakeRest4, conf)

		penalties := &models.Penalties{
			QualiBansR1: []models.Driver{
				{FirstName: "Max", LastName: "V", CarNumber: 33, DiscordHandle: "maxverstappen"},
			},
		}
		msg, err := dc4.BuildPenaltyMessage(penalties, &conf.RoundConfig)
		Expect(err).NotTo(HaveOccurred())
		// Found via normalized username — should be a mention, not a fallback
		Expect(msg.Content).To(ContainSubstring("<@2001>"))
	})

	It("paginates through members when first page is full", func() {
		fakeRest5 := new(fakes.FakeBotRestClient)
		fakeRest5.GetChannelStub = func(channelID snowflake.ID, opts ...rest.RequestOpt) (dgo.Channel, error) {
			return newGuildTextChannel(channelID, snowflake.ID(777)), nil
		}
		callCount5 := 0
		fakeRest5.GetMembersStub = func(guildID snowflake.ID, limit int, after snowflake.ID, opts ...rest.RequestOpt) ([]dgo.Member, error) {
			callCount5++
			switch callCount5 {
			case 1:
				// First page: 2 members; pagination continues because len > 0
				return []dgo.Member{
					{User: dgo.User{ID: snowflake.ID(3001), Username: "driverone"}},
					{User: dgo.User{ID: snowflake.ID(3002), Username: "drivertwo"}},
				}, nil
			case 2:
				// Second page: 1 more member
				return []dgo.Member{
					{User: dgo.User{ID: snowflake.ID(3003), Username: "driverthree"}},
				}, nil
			default:
				// Third call: empty — stops pagination
				return []dgo.Member{}, nil
			}
		}
		dc5 := newTestClient(fakeRest5, conf)

		penalties := &models.Penalties{
			QualiBansR1: []models.Driver{
				{FirstName: "D", LastName: "Three", CarNumber: 3, DiscordHandle: "driverthree"},
			},
		}
		msg, err := dc5.BuildPenaltyMessage(penalties, &conf.RoundConfig)
		Expect(err).NotTo(HaveOccurred())
		Expect(msg.Content).To(ContainSubstring("<@3003>"))
		// Pagination should have iterated: 3 GetMembers calls (page1, page2, empty)
		Expect(fakeRest5.GetMembersCallCount()).To(Equal(3))
	})

	It("uses the cached member list on a second call", func() {
		penalties := &models.Penalties{
			QualiBansR1: []models.Driver{
				{FirstName: "Max", LastName: "V", CarNumber: 42, DiscordHandle: "maxv"},
			},
		}
		// First call builds the memberList cache
		_, err := dc.BuildPenaltyMessage(penalties, &conf.RoundConfig)
		Expect(err).NotTo(HaveOccurred())

		// Second call should reuse the cache
		_, err = dc.BuildPenaltyMessage(penalties, &conf.RoundConfig)
		Expect(err).NotTo(HaveOccurred())

		// GetMembers should be called only 2 times total (page1 + empty page from first BuildPenaltyMessage)
		// not 4 times (2 pages × 2 calls)
		Expect(fakeRest.GetMembersCallCount()).To(Equal(2))
	})

	It("includes pit starts R1 in the message", func() {
		penalties := &models.Penalties{
			PitStartsR1: []models.Driver{
				{FirstName: "Max", LastName: "V", CarNumber: 42, DiscordHandle: "maxv"},
			},
		}
		msg, err := dc.BuildPenaltyMessage(penalties, &conf.RoundConfig)
		Expect(err).NotTo(HaveOccurred())
		Expect(msg.Content).To(ContainSubstring("Pit Starts R1"))
		Expect(msg.Content).To(ContainSubstring("<@"))
	})

	It("includes pit starts R1 carried-over as '(carried over)'", func() {
		callCount := 0
		fakeRest6 := new(fakes.FakeBotRestClient)
		fakeRest6.GetChannelStub = func(channelID snowflake.ID, opts ...rest.RequestOpt) (dgo.Channel, error) {
			return newGuildTextChannel(channelID, snowflake.ID(777)), nil
		}
		fakeRest6.GetMembersStub = func(guildID snowflake.ID, limit int, after snowflake.ID, opts ...rest.RequestOpt) ([]dgo.Member, error) {
			callCount++
			if callCount == 1 {
				return []dgo.Member{{User: dgo.User{ID: snowflake.ID(1001), Username: "maxv"}}}, nil
			}
			return []dgo.Member{}, nil
		}
		dc6 := newTestClient(fakeRest6, conf)
		penalties := &models.Penalties{
			PitStartsR1CarriedOver: []models.Driver{
				{FirstName: "Max", LastName: "V", CarNumber: 42, DiscordHandle: "maxv"},
			},
		}
		msg, err := dc6.BuildPenaltyMessage(penalties, &conf.RoundConfig)
		Expect(err).NotTo(HaveOccurred())
		Expect(msg.Content).To(ContainSubstring("carried over"))
	})

	It("includes quali bans R2 in the message", func() {
		penalties := &models.Penalties{
			QualiBansR2: []models.Driver{
				{FirstName: "Max", LastName: "V", CarNumber: 42, DiscordHandle: "maxv"},
			},
		}
		msg, err := dc.BuildPenaltyMessage(penalties, &conf.RoundConfig)
		Expect(err).NotTo(HaveOccurred())
		Expect(msg.Content).To(ContainSubstring("Quali Bans R2"))
		Expect(msg.Content).To(ContainSubstring("<@"))
	})

	It("includes quali bans R2 carried-over as '(carried over)'", func() {
		callCount := 0
		fakeRest7 := new(fakes.FakeBotRestClient)
		fakeRest7.GetChannelStub = func(channelID snowflake.ID, opts ...rest.RequestOpt) (dgo.Channel, error) {
			return newGuildTextChannel(channelID, snowflake.ID(777)), nil
		}
		fakeRest7.GetMembersStub = func(guildID snowflake.ID, limit int, after snowflake.ID, opts ...rest.RequestOpt) ([]dgo.Member, error) {
			callCount++
			if callCount == 1 {
				return []dgo.Member{{User: dgo.User{ID: snowflake.ID(1001), Username: "maxv"}}}, nil
			}
			return []dgo.Member{}, nil
		}
		dc7 := newTestClient(fakeRest7, conf)
		penalties := &models.Penalties{
			QualiBansR2CarriedOver: []models.Driver{
				{FirstName: "Max", LastName: "V", CarNumber: 42, DiscordHandle: "maxv"},
			},
		}
		msg, err := dc7.BuildPenaltyMessage(penalties, &conf.RoundConfig)
		Expect(err).NotTo(HaveOccurred())
		Expect(msg.Content).To(ContainSubstring("carried over"))
	})

	It("includes pit starts R2 in the message", func() {
		penalties := &models.Penalties{
			PitStartsR2: []models.Driver{
				{FirstName: "Max", LastName: "V", CarNumber: 42, DiscordHandle: "maxv"},
			},
		}
		msg, err := dc.BuildPenaltyMessage(penalties, &conf.RoundConfig)
		Expect(err).NotTo(HaveOccurred())
		Expect(msg.Content).To(ContainSubstring("Pit Starts R2"))
		Expect(msg.Content).To(ContainSubstring("<@"))
	})

	It("includes pit starts R2 carried-over as '(carried over)'", func() {
		callCount := 0
		fakeRest8 := new(fakes.FakeBotRestClient)
		fakeRest8.GetChannelStub = func(channelID snowflake.ID, opts ...rest.RequestOpt) (dgo.Channel, error) {
			return newGuildTextChannel(channelID, snowflake.ID(777)), nil
		}
		fakeRest8.GetMembersStub = func(guildID snowflake.ID, limit int, after snowflake.ID, opts ...rest.RequestOpt) ([]dgo.Member, error) {
			callCount++
			if callCount == 1 {
				return []dgo.Member{{User: dgo.User{ID: snowflake.ID(1001), Username: "maxv"}}}, nil
			}
			return []dgo.Member{}, nil
		}
		dc8 := newTestClient(fakeRest8, conf)
		penalties := &models.Penalties{
			PitStartsR2CarriedOver: []models.Driver{
				{FirstName: "Max", LastName: "V", CarNumber: 42, DiscordHandle: "maxv"},
			},
		}
		msg, err := dc8.BuildPenaltyMessage(penalties, &conf.RoundConfig)
		Expect(err).NotTo(HaveOccurred())
		Expect(msg.Content).To(ContainSubstring("carried over"))
	})

	It("returns error when GetMembers fails during driver lookup", func() {
		fakeRest9 := new(fakes.FakeBotRestClient)
		fakeRest9.GetChannelStub = func(channelID snowflake.ID, opts ...rest.RequestOpt) (dgo.Channel, error) {
			return newGuildTextChannel(channelID, snowflake.ID(777)), nil
		}
		fakeRest9.GetMembersReturns(nil, &errorMsg{msg: "members API error"})
		dc9 := newTestClient(fakeRest9, conf)

		penalties := &models.Penalties{
			QualiBansR1: []models.Driver{
				{FirstName: "Max", LastName: "V", CarNumber: 42, DiscordHandle: "maxv"},
			},
		}
		_, err := dc9.BuildPenaltyMessage(penalties, &conf.RoundConfig)
		Expect(err).To(MatchError("members API error"))
	})

	Context("GetMembers error propagates for each penalty category", func() {
		BeforeEach(func() {
			fakeRest.GetMembersReturns(nil, fmt.Errorf("members unavailable"))
		})

		It("propagates error for PitStartsR1", func() {
			penalties := &models.Penalties{
				PitStartsR1: []models.Driver{{FirstName: "Driver", LastName: "X", CarNumber: 1, DiscordHandle: "driverx"}},
			}
			_, err := dc.BuildPenaltyMessage(penalties, &conf.RoundConfig)
			Expect(err).To(HaveOccurred())
		})

		It("propagates error for QualiBansR2", func() {
			penalties := &models.Penalties{
				QualiBansR2: []models.Driver{{FirstName: "Driver", LastName: "X", CarNumber: 1, DiscordHandle: "driverx"}},
			}
			_, err := dc.BuildPenaltyMessage(penalties, &conf.RoundConfig)
			Expect(err).To(HaveOccurred())
		})

		It("propagates error for PitStartsR2", func() {
			penalties := &models.Penalties{
				PitStartsR2: []models.Driver{{FirstName: "Driver", LastName: "X", CarNumber: 1, DiscordHandle: "driverx"}},
			}
			_, err := dc.BuildPenaltyMessage(penalties, &conf.RoundConfig)
			Expect(err).To(HaveOccurred())
		})

		It("propagates error for PitStartsR1CarriedOver", func() {
			penalties := &models.Penalties{
				PitStartsR1CarriedOver: []models.Driver{{FirstName: "Driver", LastName: "X", CarNumber: 1, DiscordHandle: "driverx"}},
			}
			_, err := dc.BuildPenaltyMessage(penalties, &conf.RoundConfig)
			Expect(err).To(HaveOccurred())
		})

		It("propagates error for QualiBansR1CarriedOver", func() {
			penalties := &models.Penalties{
				QualiBansR1CarriedOver: []models.Driver{{FirstName: "Driver", LastName: "X", CarNumber: 1, DiscordHandle: "driverx"}},
			}
			_, err := dc.BuildPenaltyMessage(penalties, &conf.RoundConfig)
			Expect(err).To(HaveOccurred())
		})

		It("propagates error for QualiBansR2CarriedOver", func() {
			penalties := &models.Penalties{
				QualiBansR2CarriedOver: []models.Driver{{FirstName: "Driver", LastName: "X", CarNumber: 1, DiscordHandle: "driverx"}},
			}
			_, err := dc.BuildPenaltyMessage(penalties, &conf.RoundConfig)
			Expect(err).To(HaveOccurred())
		})

		It("propagates error for PitStartsR2CarriedOver", func() {
			penalties := &models.Penalties{
				PitStartsR2CarriedOver: []models.Driver{{FirstName: "Driver", LastName: "X", CarNumber: 1, DiscordHandle: "driverx"}},
			}
			_, err := dc.BuildPenaltyMessage(penalties, &conf.RoundConfig)
			Expect(err).To(HaveOccurred())
		})

		It("propagates error for QualiBansR1", func() {
			penalties := &models.Penalties{
				QualiBansR1: []models.Driver{{FirstName: "Driver", LastName: "X", CarNumber: 1, DiscordHandle: "driverx"}},
			}
			_, err := dc.BuildPenaltyMessage(penalties, &conf.RoundConfig)
			Expect(err).To(HaveOccurred())
		})
	})
})

var _ = Describe("CreateBriefingEvent", func() {
	var (
		fakeRest *fakes.FakeBotRestClient
		conf     *config.Config
		dc       *discord.DiscordClient
	)

	BeforeEach(func() {
		fakeRest = new(fakes.FakeBotRestClient)
		conf = &config.Config{
			BotConfig: config.BotConfig{
				DiscordChannelId:         snowflake.ID(111),
				DiscordBriefingChannelId: snowflake.ID(222),
				DiscordRoleName:          "Rookies",
			},
			RoundConfig: config.RoundConfig{
				NextRound:     config.Round{Number: 5, Track: "Monza"},
				PreviousRound: config.Round{Number: 4, Track: "Spa", PenaltyTrackerLink: "https://example.com/tracker"},
			},
		}
		dc = newTestClient(fakeRest, conf)

		fakeRest.GetChannelStub = func(channelID snowflake.ID, opts ...rest.RequestOpt) (dgo.Channel, error) {
			return newGuildTextChannel(channelID, snowflake.ID(777)), nil
		}
		fakeRest.GetRolesReturns([]dgo.Role{{Name: "Rookies", ID: snowflake.ID(500)}}, nil)
		fakeRest.CreateGuildScheduledEventReturns(&dgo.GuildScheduledEvent{}, nil)
	})

	It("schedules the event at 7:45 PM Eastern on the next Monday", func() {
		err := dc.CreateBriefingEvent(&conf.RoundConfig)
		Expect(err).NotTo(HaveOccurred())

		Expect(fakeRest.CreateGuildScheduledEventCallCount()).To(Equal(1))
		_, eventCreate, _ := fakeRest.CreateGuildScheduledEventArgsForCall(0)
		loc, _ := time.LoadLocation("America/New_York")
		scheduledTime := eventCreate.ScheduledStartTime.In(loc)
		Expect(scheduledTime.Weekday()).To(Equal(time.Monday))
		Expect(scheduledTime.Hour()).To(Equal(19))
		Expect(scheduledTime.Minute()).To(Equal(45))
	})

	It("returns error when GetChannel fails", func() {
		fakeRest.GetChannelReturns(nil, &errorMsg{msg: "channel not found"})
		err := dc.CreateBriefingEvent(&conf.RoundConfig)
		Expect(err).To(MatchError("channel not found"))
	})

	It("returns error when CreateGuildScheduledEvent fails", func() {
		fakeRest.CreateGuildScheduledEventReturns(nil, &errorMsg{msg: "event creation failed"})
		err := dc.CreateBriefingEvent(&conf.RoundConfig)
		Expect(err).To(MatchError("event creation failed"))
	})

	It("does not call GetChannel a second time when guild is already cached", func() {
		fakeRest.CreateGuildScheduledEventReturns(&dgo.GuildScheduledEvent{}, nil)

		err := dc.CreateBriefingEvent(&conf.RoundConfig)
		Expect(err).NotTo(HaveOccurred())
		err = dc.CreateBriefingEvent(&conf.RoundConfig)
		Expect(err).NotTo(HaveOccurred())

		Expect(fakeRest.GetChannelCallCount()).To(Equal(1))
	})

	It("includes the round number and track in the event name", func() {
		fakeRest.CreateGuildScheduledEventReturns(&dgo.GuildScheduledEvent{}, nil)

		err := dc.CreateBriefingEvent(&conf.RoundConfig)
		Expect(err).NotTo(HaveOccurred())

		Expect(fakeRest.CreateGuildScheduledEventCallCount()).To(Equal(1))
		_, eventCreate, _ := fakeRest.CreateGuildScheduledEventArgsForCall(0)
		Expect(eventCreate.Name).To(ContainSubstring("5"))
		Expect(eventCreate.Name).To(ContainSubstring("Monza"))
	})

	It("returns error when the configured channel is not a guild text channel", func() {
		var dmChannel dgo.DMChannel
		if err := json.Unmarshal([]byte(`{"id":"111","type":1}`), &dmChannel); err != nil {
			Fail("failed to create DM channel: " + err.Error())
		}
		fakeRest.GetChannelReturns(dmChannel, nil)
		err := dc.CreateBriefingEvent(&conf.RoundConfig)
		Expect(err).To(HaveOccurred())
		Expect(err.Error()).To(ContainSubstring("not a guild channel"))
	})
})

var _ = Describe("SendMessage", func() {
	var (
		fakeRest *fakes.FakeBotRestClient
		conf     *config.Config
		dc       *discord.DiscordClient
	)

	BeforeEach(func() {
		fakeRest = new(fakes.FakeBotRestClient)
		conf = &config.Config{
			BotConfig: config.BotConfig{
				DiscordChannelId: snowflake.ID(111),
			},
		}
		dc = newTestClient(fakeRest, conf)
	})

	It("calls CreateMessage on the configured channel with the given message", func() {
		fakeRest.CreateMessageReturns(&dgo.Message{ID: snowflake.ID(999)}, nil)
		msg := dgo.NewMessageCreate().WithContent("test message")

		result, err := dc.SendMessage(msg)
		Expect(err).NotTo(HaveOccurred())
		Expect(result.ID).To(Equal(snowflake.ID(999)))

		Expect(fakeRest.CreateMessageCallCount()).To(Equal(1))
		chanID, content, _ := fakeRest.CreateMessageArgsForCall(0)
		Expect(chanID).To(Equal(snowflake.ID(111)))
		Expect(content.Content).To(Equal("test message"))
	})

	It("propagates an error from CreateMessage", func() {
		fakeRest.CreateMessageReturns(nil, &errorMsg{msg: "discord API unavailable"})

		_, err := dc.SendMessage(dgo.MessageCreate{})
		Expect(err).To(MatchError("discord API unavailable"))
	})
})

var _ = Describe("BuildBriefingMessage", func() {
	var (
		fakeRest *fakes.FakeBotRestClient
		conf     *config.Config
		dc       *discord.DiscordClient
	)

	BeforeEach(func() {
		fakeRest = new(fakes.FakeBotRestClient)
		conf = &config.Config{
			BotConfig: config.BotConfig{
				DiscordChannelId:         snowflake.ID(111),
				DiscordBriefingChannelId: snowflake.ID(222),
				DiscordRoleName:          "Rookies",
			},
			RoundConfig: config.RoundConfig{
				NextRound:     config.Round{Number: 5, Track: "Monza"},
				PreviousRound: config.Round{Number: 4, Track: "Spa", PenaltyTrackerLink: "https://example.com/tracker"},
			},
		}
		dc = newTestClient(fakeRest, conf)

		fakeRest.GetChannelStub = func(channelID snowflake.ID, opts ...rest.RequestOpt) (dgo.Channel, error) {
			return newGuildTextChannel(channelID, snowflake.ID(777)), nil
		}
		fakeRest.GetRolesReturns([]dgo.Role{{Name: "Rookies", ID: snowflake.ID(500)}}, nil)
		fakeRest.GetMembersReturns([]dgo.Member{}, nil)
	})

	It("includes a role mention in the message", func() {
		penalties := &models.Penalties{}
		msg, err := dc.BuildBriefingMessage(penalties, "https://docs.google.com/briefing", &conf.RoundConfig)
		Expect(err).NotTo(HaveOccurred())
		Expect(msg.Content).To(ContainSubstring("<@&500>"))
	})

	It("includes the briefing doc URL", func() {
		penalties := &models.Penalties{}
		msg, err := dc.BuildBriefingMessage(penalties, "https://docs.google.com/briefing", &conf.RoundConfig)
		Expect(err).NotTo(HaveOccurred())
		Expect(msg.Content).To(ContainSubstring("https://docs.google.com/briefing"))
	})

	It("includes the next round number", func() {
		penalties := &models.Penalties{}
		msg, err := dc.BuildBriefingMessage(penalties, "https://example.com/doc", &conf.RoundConfig)
		Expect(err).NotTo(HaveOccurred())
		Expect(msg.Content).To(ContainSubstring("Round 5"))
	})

	It("includes the penalty tracker link", func() {
		penalties := &models.Penalties{}
		msg, err := dc.BuildBriefingMessage(penalties, "https://example.com/doc", &conf.RoundConfig)
		Expect(err).NotTo(HaveOccurred())
		Expect(msg.Content).To(ContainSubstring("https://example.com/tracker"))
	})

	It("announces the briefing at 7:45 PM Eastern on Monday", func() {
		penalties := &models.Penalties{}
		msg, err := dc.BuildBriefingMessage(penalties, "https://example.com/doc", &conf.RoundConfig)
		Expect(err).NotTo(HaveOccurred())

		_, timestamp, found := strings.Cut(msg.Content, "briefing is at <t:")
		Expect(found).To(BeTrue())
		var seconds int64
		_, err = fmt.Sscanf(timestamp, "%d>", &seconds)
		Expect(err).NotTo(HaveOccurred())
		loc, err := time.LoadLocation("America/New_York")
		Expect(err).NotTo(HaveOccurred())
		announcedTime := time.Unix(seconds, 0).In(loc)
		Expect(announcedTime.Weekday()).To(Equal(time.Monday))
		Expect(announcedTime.Format("15:04")).To(Equal("19:45"))
	})

	It("returns error when the role is not found", func() {
		fakeRest.GetRolesReturns([]dgo.Role{{Name: "OtherRole", ID: snowflake.ID(501)}}, nil)
		penalties := &models.Penalties{}
		_, err := dc.BuildBriefingMessage(penalties, "https://example.com/doc", &conf.RoundConfig)
		Expect(err).To(HaveOccurred())
		Expect(err.Error()).To(ContainSubstring("Rookies"))
	})

	It("returns error when GetRoles fails", func() {
		fakeRest.GetRolesReturns(nil, &errorMsg{msg: "roles API error"})
		penalties := &models.Penalties{}
		_, err := dc.BuildBriefingMessage(penalties, "https://example.com/doc", &conf.RoundConfig)
		Expect(err).To(MatchError("roles API error"))
	})

	It("returns error when GetChannel fails", func() {
		fakeRest.GetChannelReturns(nil, &errorMsg{msg: "channel error"})
		penalties := &models.Penalties{}
		_, err := dc.BuildBriefingMessage(penalties, "https://example.com/doc", &conf.RoundConfig)
		Expect(err).To(MatchError("channel error"))
	})
})

type errorMsg struct {
	msg string
}

func (e *errorMsg) Error() string {
	return e.msg
}
