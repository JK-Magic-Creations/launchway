package brokers

import (
	"bufio"
	"context"
	"encoding/binary"
	"io"
	"net"
	"syscall"
	"testing"
	"time"

	"github.com/jk-magic-creations/launchway/internal/eventsrc"
)

func allowAll(t *testing.T) {
	old := eventsrc.DialControl
	eventsrc.DialControl = func(string, string, syscall.RawConn) error { return nil }
	t.Cleanup(func() { eventsrc.DialControl = old })
}

func readPacket(r *bufio.Reader) (typ int, body []byte, err error) {
	first, err := r.ReadByte()
	if err != nil {
		return 0, nil, err
	}
	n, mul := 0, 1
	for {
		d, err := r.ReadByte()
		if err != nil {
			return 0, nil, err
		}
		n += int(d&127) * mul
		mul *= 128
		if d&128 == 0 {
			break
		}
	}
	body = make([]byte, n)
	_, err = io.ReadFull(r, body)
	return int(first >> 4), body, err
}

// fakeBroker accepts one MQTT client: CONNACK, SUBACK, then one QoS 1 publish whose PUBACK it reports.
func fakeBroker(t *testing.T) (string, chan int) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { ln.Close() })
	acked := make(chan int, 4)
	go func() {
		conn, err := ln.Accept()
		if err != nil {
			return
		}
		defer conn.Close()
		r := bufio.NewReader(conn)
		for {
			typ, body, err := readPacket(r)
			if err != nil {
				return
			}
			switch typ {
			case 1: // CONNECT
				_, _ = conn.Write([]byte{2 << 4, 2, 0, 0})
			case 8: // SUBSCRIBE
				_, _ = conn.Write([]byte{9 << 4, 3, body[0], body[1], 1})
				topic := "plant/1/alarms"
				p := append([]byte{0, byte(len(topic))}, topic...)
				p = append(p, 0, 7)
				p = append(p, []byte(`{"alarm":"hot"}`)...)
				_, _ = conn.Write(append([]byte{3<<4 | 2, byte(len(p))}, p...))
			case 12: // PINGREQ
				_, _ = conn.Write([]byte{13 << 4, 0})
			case 4: // PUBACK
				acked <- int(binary.BigEndian.Uint16(body))
			}
		}
	}()
	return ln.Addr().String(), acked
}

func TestMQTTSendsPubackOnlyAfterTheAcknowledgement(t *testing.T) {
	allowAll(t)
	addr, acked := fakeBroker(t)
	c, err := mqttAdapter{}.Open(context.Background(), eventsrc.Config{Settings: map[string]string{"address": addr, "topic": "plant/+/alarms", "client_id": "lw-test"}})
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	ms, err := c.Poll(context.Background(), 5)
	if err != nil || len(ms) != 1 || string(ms[0].Body) != `{"alarm":"hot"}` || ms[0].Headers["topic"] != "plant/1/alarms" || ms[0].ID != "" {
		t.Fatalf("%+v %v", ms, err)
	}
	select {
	case <-acked:
		t.Fatal("PUBACK before the acknowledgement")
	case <-time.After(150 * time.Millisecond):
	}
	if err := c.Ack(context.Background(), ms); err != nil {
		t.Fatal(err)
	}
	select {
	case id := <-acked:
		if id != 7 {
			t.Errorf("acknowledged packet %d", id)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("no PUBACK")
	}
}

func TestAdaptersFailClosedWithNoEgressControl(t *testing.T) {
	old := eventsrc.DialControl
	eventsrc.DialControl = nil
	defer func() { eventsrc.DialControl = old }()
	addr, _ := fakeBroker(t)
	if _, err := (mqttAdapter{}).Open(context.Background(), eventsrc.Config{Settings: map[string]string{"address": addr, "topic": "t", "client_id": "x"}}); err == nil {
		t.Fatal("an adapter connected with no egress control")
	}
}
