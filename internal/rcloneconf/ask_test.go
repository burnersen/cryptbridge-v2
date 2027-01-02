// CryptCentral (https://github.com/burnersen/CryptCentral)
// Copyright (C) 2026 burnersen (name and origin: NOTICE.md)
// SPDX-License-Identifier: AGPL-3.0-only

package rcloneconf

import (
	"context"
	"errors"
	"testing"

	"github.com/rclone/rclone/fs"
	"github.com/rclone/rclone/fs/config/configmap"
)

// A backend that asks like OneDrive with two drives.
func init() {
	fs.Register(&fs.RegInfo{
		Name: "asktest",
		NewFs: func(context.Context, string, string, configmap.Mapper) (fs.Fs, error) {
			return nil, errors.New("not for use")
		},
		Config: func(ctx context.Context, name string, m configmap.Mapper, in fs.ConfigIn) (*fs.ConfigOut, error) {
			switch in.State {
			case "":
				return fs.ConfigChoose("picked", "config_driveid", "Select drive you want to use", 2, func(i int) (string, string) {
					return []string{"d1", "d2"}[i], []string{"OneDrive (personal)", "Team (business)"}[i]
				})
			case "picked":
				m.Set("drive_id", in.Result)
				return nil, nil
			}
			return nil, errors.New("unknown state")
		},
		Options: []fs.Option{{Name: "drive_id"}},
	})
	services = append(services, Service{Type: "asktest", Title: "Ask test", App: AppNone,
		asks: map[string]bool{"config_driveid": true}, keeps: map[string]string{"config_driveid": "drive_id"}})
}

func TestTheUserChoosesTheDrive(t *testing.T) {
	s := New(nil, nil)
	Install(s)
	ctx := context.Background()

	err := Create(ctx, "od", "asktest", nil)
	var ask *AskError
	if !errors.As(err, &ask) || ask.Question.Name != "config_driveid" || len(ask.Question.Choices) != 2 || ask.Question.Choices[1].Help != "Team (business)" {
		t.Fatalf("no question: %v", err)
	}
	if !s.HasSection("od") {
		t.Fatal("the half made remote must stay while the user chooses")
	}
	if err := Continue(ctx, "od", ask.Question, "d9"); err == nil || s.HasSection("od") {
		t.Fatalf("an answer outside the choices: %v, remote kept %v", err, s.HasSection("od"))
	}

	if err := Create(ctx, "od", "asktest", nil); !errors.As(err, &ask) {
		t.Fatal(err)
	}
	if err := Continue(ctx, "od", ask.Question, "d2"); err != nil {
		t.Fatal(err)
	}
	if v, _ := s.GetValue("od", "drive_id"); v != "d2" {
		t.Fatalf("drive %q", v)
	}

	// A new sign-in keeps the drive without asking.
	if err := Recreate(ctx, "od-signin", "asktest", s.Snapshot()["od"]); err != nil {
		t.Fatal(err)
	}
	if v, _ := s.GetValue("od-signin", "drive_id"); v != "d2" {
		t.Fatalf("kept drive %q", v)
	}
	Abandon("od-signin")
	if s.HasSection("od-signin") {
		t.Fatal("abandoned remote still there")
	}
}
