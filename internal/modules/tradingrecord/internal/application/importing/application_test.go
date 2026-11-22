package importing

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	command "github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/importcreate"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/domain/account"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/domain/importing"
	pinport "github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/port/outbound/importpins"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/port/outbound/persistence"
)

func request() command.Command {
	return command.Command{
		OwnerID:              "1",
		BookID:               "2",
		Key:                  "key",
		SourceTimezone:       "Asia/Seoul",
		ReviewTimezone:       "UTC",
		DeclaredPositionMode: "ONE_WAY",
	}
}

func TestMalformedInputStopsBeforeAuthorityAndTx(t *testing.T) {
	cases := map[string]func(*command.Command){
		"owner zero":         func(c *command.Command) { c.OwnerID = "0" },
		"owner leading zero": func(c *command.Command) { c.OwnerID = "01" },
		"owner overflow":     func(c *command.Command) { c.OwnerID = "9223372036854775808" },
		"book plus":          func(c *command.Command) { c.BookID = "+2" },
		"key empty":          func(c *command.Command) { c.Key = "" },
		"key unicode":        func(c *command.Command) { c.Key = "한글" },
		"key long":           func(c *command.Command) { c.Key = strings.Repeat("k", 129) },
		"mode":               func(c *command.Command) { c.DeclaredPositionMode = "HEDGE" },
		"source":             func(c *command.Command) { c.SourceTimezone = "Local" },
		"review":             func(c *command.Command) { c.ReviewTimezone = "UTC+09:00" },
		"reference": func(c *command.Command) {
			s := strings.Repeat("😀", 101)
			c.ClientRequestReference = &s
		},
		"invalid reference": func(c *command.Command) {
			s := string([]byte{0xff})
			c.ClientRequestReference = &s
		},
		"policy": func(c *command.Command) {
			s := ""
			c.DataPolicyVersion = &s
		},
	}

	for name, change := range cases {
		t.Run(name, func(t *testing.T) {
			called := false
			s, err := New(func(context.Context, func(context.Context, persistence.ImportCreationStore) error) error {
				called = true
				return nil
			},
				func(context.Context, *string) (pinport.PreparedSelection, error) {
					called = true
					return pinport.PreparedSelection{}, nil
				},
				func(context.Context) (importing.ID, error) {
					called = true
					return 1, nil
				}, time.Now,
				func(context.Context, account.OwnerID) error {
					called = true
					return nil
				}, time.Second)
			if err != nil {
				t.Fatal(err)
			}

			cmd := request()
			change(&cmd)
			if got, err := s.Execute(context.Background(), cmd); err == nil || got.SessionID != "" || called {
				t.Fatal("invalid input reached dependency")
			}
		})
	}
}

func TestCanceledAndDeniedCallsDoNotReachTransaction(t *testing.T) {
	want := errors.New("authority denied")
	called := false
	s, err := New(func(context.Context, func(context.Context, persistence.ImportCreationStore) error) error {
		called = true
		return nil
	},
		func(context.Context, *string) (pinport.PreparedSelection, error) {
			called = true
			return pinport.PreparedSelection{}, nil
		},
		func(context.Context) (importing.ID, error) {
			called = true
			return 1, nil
		}, time.Now,
		func(context.Context, account.OwnerID) error { return want }, time.Second)
	if err != nil {
		t.Fatal(err)
	}

	if _, err := s.Execute(context.Background(), request()); !errors.Is(err, want) || called {
		t.Fatal("authority denial bypassed")
	}

	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := s.Execute(ctx, request()); !errors.Is(err, context.Canceled) || called {
		t.Fatal("cancellation bypassed")
	}

	var absent *Service
	if _, err := absent.Execute(ctx, request()); !errors.Is(err, command.ErrUnavailable) {
		t.Fatal("nil service accepted")
	}
}

func TestFingerprintUsesUTF8LengthAndOriginalPolicy(t *testing.T) {
	cmd := request()
	value := "한글😀"
	cmd.ClientRequestReference = &value
	got := fingerprint(cmd, "POLICY_V1")
	if got != "628f7a4fc0483c1be5a2863cb95464c45cc1f7ab3fd713417fd0d57f7965235e" {
		t.Fatal("legacy A byte codec changed", got)
	}
	if got == fingerprint(cmd, "POLICY_V2") {
		t.Fatal("policy omitted from fingerprint")
	}

	cmd.ClientRequestReference = nil
	none := fingerprint(cmd, "POLICY_V1")
	value = ""
	cmd.ClientRequestReference = &value
	if none != fingerprint(cmd, "POLICY_V1") {
		t.Fatal("nil/empty reference changed identity")
	}
}
