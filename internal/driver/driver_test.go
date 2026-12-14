package driver

import (
	"errors"
	"strings"
	"testing"

	sdkModel "github.com/edgexfoundry/device-sdk-go/v4/pkg/models"
	"github.com/edgexfoundry/go-mod-core-contracts/v4/clients/logger"
	"github.com/edgexfoundry/go-mod-core-contracts/v4/common"
)

func TestHandleReadCommandsReturnsRejectedResources(t *testing.T) {
	s := &Driver{lc: logger.NewMockClient(), s7Clients: map[string]*S7Client{"plc": {}}}
	reqs := []sdkModel.CommandRequest{
		{DeviceResourceName: "marker", Type: common.ValueTypeUint8, Attributes: map[string]any{"NodeName": "MB10"}},
		{DeviceResourceName: "word", Type: common.ValueTypeBool, Attributes: map[string]any{"NodeName": "DB1.DBW4"}},
	}
	_, err := s.HandleReadCommands("plc", nil, reqs)
	if err == nil {
		t.Fatal("rejected resources were read without an error")
	}
	for _, want := range []string{"marker", "MB10", "word", "DB1.DBW4"} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("error %q does not name %s", err, want)
		}
	}
}

func TestJoinErrorsGroupsSameReason(t *testing.T) {
	offline := errors.New("i/o timeout")
	var reqs []sdkModel.CommandRequest
	for _, name := range []string{"a", "b", "bad", "ok", "c", "d", "e"} {
		reqs = append(reqs, sdkModel.CommandRequest{DeviceResourceName: name})
	}
	// the same text from another batch is the same reason
	errs := []error{offline, offline, errors.New("bad address"), nil, errors.New("i/o timeout"), offline, offline}

	err := joinErrors(reqs, errs)
	want := "a, b, c and 2 more: i/o timeout\nbad: bad address"
	if err == nil || err.Error() != want {
		t.Fatalf("joinErrors = %q, want %q", err, want)
	}
	if !errors.Is(err, offline) {
		t.Error("the joined error does not wrap the cause")
	}
}
