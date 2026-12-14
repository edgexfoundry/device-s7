package driver

import (
	"bytes"
	"errors"
	"net"
	"strings"
	"testing"

	sdkModel "github.com/edgexfoundry/device-sdk-go/v4/pkg/models"
	"github.com/edgexfoundry/go-mod-core-contracts/v4/clients/logger"
	"github.com/edgexfoundry/go-mod-core-contracts/v4/common"
	"github.com/edgexfoundry/go-mod-core-contracts/v4/models"
	"github.com/robinson/gos7"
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

// fakePLC keeps the bytes of one data block.
type fakePLC struct {
	gos7.Client
	db []byte
}

func (p *fakePLC) AGWriteDB(_ int, start int, size int, buffer []byte) error {
	copy(p.db[start:start+size], buffer)
	return nil
}

func (p *fakePLC) AGWriteMulti(items []gos7.S7DataItem, count int) error {
	for _, it := range items[:count] {
		copy(p.db[it.Start:it.Start+it.Amount], it.Data)
	}
	return nil
}

func TestHandleWriteCommandsKeepsOrder(t *testing.T) {
	large := bytes.Repeat([]byte{1}, 400) // too large for one PDU
	binary := func(name, node string, v []byte) (sdkModel.CommandRequest, *sdkModel.CommandValue) {
		cv, err := sdkModel.NewCommandValue(name, common.ValueTypeBinary, v)
		if err != nil {
			t.Fatal(err)
		}
		return sdkModel.CommandRequest{DeviceResourceName: name, Type: common.ValueTypeBinary,
			Attributes: map[string]any{"NodeName": node}}, cv
	}
	largeReq, largeValue := binary("large", "DB1.DBB0.400", large)
	firstReq, firstValue := binary("first", "DB1.DBB0.1", []byte{2})
	lastReq, lastValue := binary("last", "DB1.DBB1.1", []byte{3})

	plc := &fakePLC{db: make([]byte, 400)}
	s := &Driver{lc: logger.NewMockClient(), s7Clients: map[string]*S7Client{"plc": {Client: plc}}}
	// the large write overlaps both: it replaces the first one and is changed by the last one
	err := s.HandleWriteCommands("plc", nil, []sdkModel.CommandRequest{firstReq, largeReq, lastReq},
		[]*sdkModel.CommandValue{firstValue, largeValue, lastValue})
	if err != nil {
		t.Fatal(err)
	}
	if got, want := plc.db[:3], []byte{1, 3, 1}; !bytes.Equal(got, want) {
		t.Errorf("the block starts with %v, want %v", got, want)
	}
}

// offlinePLC returns the protocols of a PLC that refuses the connection.
func offlinePLC(t *testing.T) map[string]models.ProtocolProperties {
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	port := l.Addr().(*net.TCPAddr).Port
	if err := l.Close(); err != nil {
		t.Fatal(err)
	}
	return map[string]models.ProtocolProperties{Protocol: {"Host": "127.0.0.1", "Port": port, "Rack": 0, "Slot": 1,
		"Timeout": 1, "IdleTimeout": 1}}
}

func TestOfflineReturnsConnectionError(t *testing.T) {
	for _, node := range []string{"DB1.DBB0.4", "DB1.DBB0.400"} { // one fits a request, one does not
		s := &Driver{lc: logger.NewMockClient(), s7Clients: map[string]*S7Client{}}
		protocols := offlinePLC(t)
		a, err := parseAddress(node)
		if err != nil {
			t.Fatal(err)
		}
		cv, err := sdkModel.NewCommandValue("r", common.ValueTypeBinary, make([]byte, a.Count))
		if err != nil {
			t.Fatal(err)
		}
		reqs := []sdkModel.CommandRequest{{DeviceResourceName: "r", Type: common.ValueTypeBinary,
			Attributes: map[string]any{"NodeName": node}}}

		_, readErr := s.HandleReadCommands("plc", protocols, reqs)
		writeErr := s.HandleWriteCommands("plc", protocols, reqs, []*sdkModel.CommandValue{cv})
		for op, err := range map[string]error{"read": readErr, "write": writeErr} {
			if err == nil || !strings.Contains(err.Error(), "not connected") {
				t.Errorf("%s of %s: %v, want the connection error", op, node, err)
			}
		}
	}
}
