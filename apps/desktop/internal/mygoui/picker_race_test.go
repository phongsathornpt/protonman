//go:build desktop_mygo

package mygoui

import (
	"errors"
	"testing"

	"github.com/phongsathornpt/protonman/apps/desktop/internal/controller"
)

func TestRemotePickerIgnoresStaleResponses(t *testing.T) {
	fc := newFakeController(t.TempDir())
	st := newAppStore(fc, "mocha", nil)
	st.modal.Set("remote-picker")
	st.modalOpen.Set(true)

	genA := st.nextRemotePickerGen()
	genB := st.nextRemotePickerGen()

	// Newer response B arrives first, then stale response A (both data and error).
	st.applyRemotePickerResult(genB, "ssh-1", controller.RemoteDirList{Path: "/b", Parent: "/"}, nil)
	st.applyRemotePickerResult(genA, "ssh-1", controller.RemoteDirList{Path: "/a", Parent: "/"}, nil)
	st.applyRemotePickerResult(genA, "ssh-1", controller.RemoteDirList{}, errors.New("stale error"))

	if rp := st.remotePicker.Peek(); rp == nil || rp.Path != "/b" {
		t.Fatalf("stale /a overwrote remotePicker: %+v", rp)
	}
	if errMsg := st.remotePickerErr.Peek(); errMsg != "" {
		t.Fatalf("stale error leaked into remotePickerErr: %q", errMsg)
	}

	// Closing modal invalidates in-flight response.
	genC := st.nextRemotePickerGen()
	st.closeModal(true)
	st.applyRemotePickerResult(genC, "ssh-1", controller.RemoteDirList{Path: "/c", Parent: "/"}, nil)
	if rp := st.remotePicker.Peek(); rp == nil || rp.Path != "/b" {
		t.Fatalf("closed modal accepted stale /c: %+v", rp)
	}
}
