package application

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	command "github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/importcreate"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/importing/internal/port"
	pinport "github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/importing/internal/port/importpins"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/domain/ident"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/domain/lifecycle"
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
			s, err := New(func(context.Context, func(context.Context, port.ImportCreationStore) error) error {
				called = true
				return nil
			},
				func(context.Context, *string) (pinport.PreparedSelection, error) {
					called = true
					return pinport.PreparedSelection{}, nil
				},
				func(context.Context) (ident.SessionID, error) {
					called = true
					return 1, nil
				}, time.Now,
				func(context.Context, ident.OwnerID) error {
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
	s, err := New(func(context.Context, func(context.Context, port.ImportCreationStore) error) error {
		called = true
		return nil
	},
		func(context.Context, *string) (pinport.PreparedSelection, error) {
			called = true
			return pinport.PreparedSelection{}, nil
		},
		func(context.Context) (ident.SessionID, error) {
			called = true
			return 1, nil
		}, time.Now,
		func(context.Context, ident.OwnerID) error { return want }, time.Second)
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

func TestImportCreationSequence(t *testing.T) {
	for _, policy := range []*string{nil, text("POLICY_V1")} {
		name := "omitted policy"
		if policy != nil {
			name = "explicit policy"
		}

		t.Run(name, func(t *testing.T) {
			r := newCreationRig(t)
			cmd := request()
			cmd.DataPolicyVersion = policy
			cmd.ClientRequestReference = text("reference")
			completed := "31 " + fingerprint(cmd, "POLICY_V1")
			// The caller may reuse its values once Execute has started.
			r.before["authorize"] = func() {
				*cmd.ClientRequestReference = "changed by the caller"
				if policy != nil {
					*policy = "changed by the caller"
				}
			}

			// Pins, the ID and the time are chosen between the two transactions.
			r.want(t, cmd, "31", nil,
				preflightMiss, "pins id clock", "begin fence parent insert complete commit")

			if (r.askedPolicy != nil) != (policy != nil) || policy != nil && *r.askedPolicy != "POLICY_V1" {
				t.Fatal("wrong policy requested", r.askedPolicy)
			}
			if r.completed != completed {
				t.Fatal("completed another request", r.completed)
			}
			if got := r.inserted; got.ID != newSession ||
				got.BookID != 2 ||
				got.Owner != 1 ||
				got.SourceTimezone != "Asia/Seoul" ||
				got.ReviewTimezone != "UTC" ||
				got.Policy != r.prepared.Pins().Policy() ||
				!got.CreatedAt.Equal(createdAt) {
				t.Fatalf("inserted %+v", got)
			}
		})
	}
}

func TestImportCreationStopsAtFailedStep(t *testing.T) {
	const prepared = "pins id clock"
	foreign := func(r *creationRig) { r.parent.Owner = 9 }
	deleting := func(r *creationRig) { r.parent.Status = lifecycle.DeletionPending }

	for _, test := range []struct {
		name   string
		change func(*creationRig)
		want   error
		steps  []string
	}{
		{"begin", func(r *creationRig) { r.fail["begin"] = errStep }, errStep, []string{"authorize begin"}},
		{"no store in preflight", func(r *creationRig) { r.noStore = 1 }, command.ErrUnavailable,
			[]string{"authorize begin rollback"}},
		{"lookup", func(r *creationRig) { r.fail["lookup"] = errStep }, errStep,
			[]string{"authorize begin lookup rollback"}},
		{"parent", func(r *creationRig) { r.fail["parent"] = errStep }, errStep,
			[]string{"authorize begin lookup parent rollback"}},
		{"parent of another owner", foreign, command.ErrIntegrity,
			[]string{"authorize begin lookup parent rollback"}},
		{"deleted parent", deleting, command.ErrDeleted,
			[]string{"authorize begin lookup parent rollback"}},
		{"preflight commit", func(r *creationRig) { r.fail["commit#1"] = errStep }, errStep,
			[]string{preflightMiss}},
		{"replay commit", func(r *creationRig) {
			r.lookup = r.replayOf(request())
			r.fail["commit#1"] = errStep
		}, errStep, []string{"authorize begin lookup parent receipt commit"}},
		// A failed final transaction ends the request. It never starts the recovery check.
		{"no store in creation", func(r *creationRig) { r.noStore = 2 }, command.ErrUnavailable,
			[]string{preflightMiss, prepared, "begin rollback"}},
		{"fence", func(r *creationRig) { r.fail["fence"] = errStep }, errStep,
			[]string{preflightMiss, prepared, "begin fence rollback"}},
		{"parent in creation", func(r *creationRig) { r.fail["parent#2"] = errStep }, errStep,
			[]string{preflightMiss, prepared, "begin fence parent rollback"}},
		{"parent moved since preflight", func(r *creationRig) { r.before["fence"] = func() { foreign(r) } },
			command.ErrIntegrity, []string{preflightMiss, prepared, "begin fence parent rollback"}},
		{"parent deleted since preflight", func(r *creationRig) { r.before["fence"] = func() { deleting(r) } },
			command.ErrDeleted, []string{preflightMiss, prepared, "begin fence parent rollback"}},
		{"invalid Session", func(r *creationRig) { r.at = time.Time{} }, command.ErrIntegrity,
			[]string{preflightMiss, prepared, "begin fence parent rollback"}},
		{"insert", func(r *creationRig) { r.fail["insert"] = errStep }, errStep,
			[]string{preflightMiss, prepared, "begin fence parent insert rollback"}},
		{"complete", func(r *creationRig) { r.fail["complete"] = errStep }, errStep,
			[]string{preflightMiss, prepared, "begin fence parent insert complete rollback"}},
		{"unknown commit", func(r *creationRig) { r.fail["commit#2"] = command.ErrOutcomeUnknown },
			command.ErrOutcomeUnknown,
			[]string{preflightMiss, prepared, "begin fence parent insert complete commit"}},
	} {
		t.Run(test.name, func(t *testing.T) {
			r := newCreationRig(t)
			test.change(r)
			r.want(t, request(), "", test.want, test.steps...)
		})
	}
}

func TestImportCreationStopsWhenCanceled(t *testing.T) {
	for step, want := range map[string][]string{
		"authorize": {"authorize"},
		"pins":      {preflightMiss, "pins"},
	} {
		t.Run(step, func(t *testing.T) {
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()

			r := newCreationRig(t)
			r.before[step] = cancel
			r.wantContext(t, ctx, request(), "", context.Canceled, want...)
		})
	}
}

func TestImportRaceLoserReturnsTheStoredSession(t *testing.T) {
	r := newCreationRig(t)
	r.fence = r.replayOf(request())

	r.want(t, request(), "21", nil,
		preflightMiss, "pins id clock", "begin fence parent receipt commit")
}

func TestImportServiceRequiresItsDependencies(t *testing.T) {
	for name, remove := range map[string]func(*Service){
		"transaction": func(s *Service) { s.withTx = nil },
		"pins":        func(s *Service) { s.selectPins = nil },
		"ID":          func(s *Service) { s.nextID = nil },
		"clock":       func(s *Service) { s.now = nil },
		"authority":   func(s *Service) { s.authorize = nil },
		"probe":       func(s *Service) { s.probeTimeout = 0 },
	} {
		t.Run(name, func(t *testing.T) {
			r := newCreationRig(t)
			remove(r.service)
			s := r.service
			if _, err := New(s.withTx, s.selectPins, s.nextID, s.now, s.authorize, s.probeTimeout); !errors.Is(err, command.ErrUnavailable) {
				t.Fatal("incomplete service constructed", err)
			}
			r.want(t, request(), "", command.ErrUnavailable)
		})
	}
}
