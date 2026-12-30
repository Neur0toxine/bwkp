//go:build !native

package bwapi

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"testing"

	"github.com/Neur0toxine/bwkp/internal/native"
	"github.com/Neur0toxine/bwkp/pkg/dto/bw"
)

func TestItemMutationFolderID(t *testing.T) {
	const folderID = "9ab1d9a3-4f3f-4d66-8bc0-807c550b494e"
	for _, action := range []string{"createItem", "updateItem"} {
		for _, folder := range []string{"", folderID} {
			request := itemMutation{Action: action, FolderID: folder}
			if action == "updateItem" {
				request.ID = "34555e44-c6aa-422c-a4b3-e5e2e397e6f4"
			}
			payload, err := json.Marshal(request)
			if err != nil {
				t.Fatal(err)
			}
			var fields map[string]json.RawMessage
			if err := json.Unmarshal(payload, &fields); err != nil {
				t.Fatal(err)
			}
			got, present := fields["folderId"]
			if present != (folder != "") || (present && string(got) != `"`+folder+`"`) {
				t.Errorf("%s with folder %q sent folderId %s", action, folder, got)
			}
		}
	}
}

func TestDecodeLoginChallenge(t *testing.T) {
	tests := []struct {
		name    string
		payload string
		check   func(error) bool
	}{
		{
			name:    "two factor",
			payload: `{"type":"two-factor","providers":["authenticator","email"]}`,
			check: func(err error) bool {
				challenge, ok := errors.AsType[*TwoFactorRequiredError](err)
				return ok && slices.Equal(challenge.Providers, []string{"authenticator", "email"})
			},
		},
		{
			name:    "device verification",
			payload: `{"type":"device-verification","message":"new device verification required"}`,
			check: func(err error) bool {
				challenge, ok := errors.AsType[*DeviceVerificationRequiredError](err)
				return ok && challenge.Message == "new device verification required"
			},
		},
		{name: "unknown", payload: `{"type":"captcha"}`, check: func(err error) bool { return err != nil }},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			if err := decodeLoginChallenge([]byte(test.payload)); !test.check(err) {
				t.Fatalf("error = %v", err)
			}
		})
	}
}

func TestNativeAdapterReportsUnavailableWithoutNativeBuild(t *testing.T) {
	_, err := NewNativeClient().Login(t.Context(), LoginRequest{Email: "a@example.test"})
	if !errors.Is(err, native.ErrUnavailable) {
		t.Fatalf("error = %v", err)
	}
	session := &nativeSession{handle: 1}
	if _, err := session.Sync(t.Context()); !errors.Is(err, native.ErrUnavailable) {
		t.Fatalf("sync error = %v", err)
	}
	reader, err := session.DownloadAttachment(t.Context(), bw.Item{ID: "item"}, bw.Attachment{ID: "attachment"})
	if reader != nil || !errors.Is(err, native.ErrUnavailable) {
		t.Fatalf("reader=%v error=%v", reader, err)
	}
	if err := session.Close(); err != nil {
		t.Fatal(err)
	}
	if err := session.Close(); err != nil {
		t.Fatal(err)
	}
	if _, err := session.currentHandle(); err == nil {
		t.Fatal("closed session returned a handle")
	}
}

func TestNativeAdapterHonorsCanceledContext(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := NewNativeClient().Login(ctx, LoginRequest{}); !errors.Is(err, context.Canceled) {
		t.Fatalf("error = %v", err)
	}
}
