package dnscheck

import (
	"context"
	"encoding/binary"
	"net"
	"reflect"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"
)

// reply builds a response to query with the given records (name pointers are used for the owner names).
func reply(query []byte, rcode int, truncated bool, records ...[]byte) []byte {
	msg := append([]byte{}, query[:2]...)
	flags := uint16(0x8180) | uint16(rcode)
	if truncated {
		flags |= 0x200
	}
	msg = binary.BigEndian.AppendUint16(msg, flags)
	msg = binary.BigEndian.AppendUint16(msg, 1)
	msg = binary.BigEndian.AppendUint16(msg, uint16(len(records)))
	msg = append(msg, 0, 0, 0, 0)
	msg = append(msg, query[12:]...)
	for _, r := range records {
		msg = append(msg, r...)
	}
	return msg
}

func record(rtype int, data []byte) []byte {
	out := []byte{0xc0, 0x0c}
	out = binary.BigEndian.AppendUint16(out, uint16(rtype))
	out = binary.BigEndian.AppendUint16(out, 1)
	out = binary.BigEndian.AppendUint32(out, 60)
	out = binary.BigEndian.AppendUint16(out, uint16(len(data)))
	return append(out, data...)
}

func nameData(name string) []byte {
	encoded, _ := encodeName(name)
	return encoded
}

// serve answers each query with what handler returns (nil: no answer).
func serve(t *testing.T, handler func(query []byte, qtype int, tcp bool) []byte) string {
	t.Helper()
	udp, err := net.ListenPacket("udp", "127.0.0.1:0")
	if err != nil {
		t.Skip("no local UDP")
	}
	t.Cleanup(func() { udp.Close() })
	port := udp.LocalAddr().(*net.UDPAddr).Port
	tcp, err := net.Listen("tcp", net.JoinHostPort("127.0.0.1", itoa(port)))
	if err != nil {
		t.Skip("no local TCP on the same port")
	}
	t.Cleanup(func() { tcp.Close() })
	qtypeOf := func(query []byte) int { return int(binary.BigEndian.Uint16(query[len(query)-4:])) }
	go func() {
		buf := make([]byte, 512)
		for {
			n, addr, err := udp.ReadFrom(buf)
			if err != nil {
				return
			}
			query := append([]byte{}, buf[:n]...)
			if out := handler(query, qtypeOf(query), false); out != nil {
				_, _ = udp.WriteTo(out, addr)
			}
		}
	}()
	go func() {
		for {
			conn, err := tcp.Accept()
			if err != nil {
				return
			}
			var length [2]byte
			_, _ = readFull(conn, length[:])
			query := make([]byte, binary.BigEndian.Uint16(length[:]))
			_, _ = readFull(conn, query)
			if out := handler(query, qtypeOf(query), true); out != nil {
				_, _ = conn.Write(append(binary.BigEndian.AppendUint16(nil, uint16(len(out))), out...))
			}
			conn.Close()
		}
	}()
	return net.JoinHostPort("127.0.0.1", itoa(port))
}

func itoa(n int) string { return strconv.Itoa(n) }

func TestWireLookupReadsRecordsLikeNode(t *testing.T) {
	server := serve(t, func(query []byte, qtype int, tcp bool) []byte {
		switch qtype {
		case typeCNAME:
			return reply(query, 0, false, record(typeCNAME, nameData("target.example.net")))
		case typeA:
			return reply(query, 0, false, record(typeA, []byte{192, 0, 2, 7}))
		case typeAAAA:
			return reply(query, 0, false, record(typeAAAA, net.ParseIP("2001:db8::1").To16()))
		case typeNS:
			return reply(query, 0, false, record(typeNS, nameData("ns1.example.com")))
		}
		return nil
	})
	lookup := SystemLookup(server)
	records, err := lookup.Records(context.Background(), "www.example.com")
	if err != nil || !reflect.DeepEqual(records, []string{"target.example.net", "192.0.2.7", "2001:db8::1"}) {
		t.Fatalf("%v %v", records, err)
	}
	ns, err := lookup.Nameservers(context.Background(), "example.com")
	if err != nil || !reflect.DeepEqual(ns, []string{"ns1.example.com"}) {
		t.Fatalf("%v %v", ns, err)
	}
}

func TestWireLookupNoRecordsAndErrors(t *testing.T) {
	server := serve(t, func(query []byte, qtype int, tcp bool) []byte {
		name := string(query[13 : 13+int(query[12])])
		switch name {
		case "nodata":
			return reply(query, 0, false)
		case "nxdomain":
			return reply(query, 3, false)
		case "servfail":
			return reply(query, 2, false)
		}
		return nil // silence: a timeout
	})
	lookup := SystemLookup(server)
	for _, host := range []string{"nodata.example", "nxdomain.example"} {
		if records, err := lookup.Records(context.Background(), host); err != nil || len(records) != 0 {
			t.Errorf("%s: %v %v", host, records, err)
		}
	}
	if _, err := lookup.Records(context.Background(), "servfail.example"); err == nil || !strings.Contains(err.Error(), "ESERVFAIL servfail.example") {
		t.Errorf("servfail: %v", err)
	}
	queryTimeout = 150 * time.Millisecond
	defer func() { queryTimeout = 2 * time.Second }()
	if _, err := lookup.Nameservers(context.Background(), "silent.example"); err == nil || !strings.Contains(err.Error(), "queryNs ETIMEOUT silent.example") {
		t.Errorf("timeout: %v", err)
	}
}

func TestWireLookupFollowsATruncatedAnswerOverTCP(t *testing.T) {
	server := serve(t, func(query []byte, qtype int, tcp bool) []byte {
		if qtype != typeA {
			return reply(query, 0, false)
		}
		if !tcp {
			return reply(query, 0, true)
		}
		return reply(query, 0, false, record(typeA, []byte{203, 0, 113, 5}))
	})
	records, err := SystemLookup(server).Records(context.Background(), "big.example.com")
	if err != nil || !reflect.DeepEqual(records, []string{"203.0.113.5"}) {
		t.Fatalf("%v %v", records, err)
	}
}

func TestWireLookupQueriesWildcardNamesAndHostsAreNotConsulted(t *testing.T) {
	var mu sync.Mutex
	var asked []string
	server := serve(t, func(query []byte, qtype int, tcp bool) []byte {
		name, _, _ := readName(query, 12)
		if qtype == typeA {
			mu.Lock()
			asked = append(asked, name)
			mu.Unlock()
		}
		return reply(query, 3, false)
	})
	lookup := SystemLookup(server)
	for _, host := range []string{"*.example.com", "localhost"} {
		if records, err := lookup.Records(context.Background(), host); err != nil || len(records) != 0 {
			t.Errorf("%s: %v %v", host, records, err)
		}
	}
	mu.Lock()
	defer mu.Unlock()
	if !reflect.DeepEqual(asked, []string{"*.example.com", "localhost"}) {
		t.Errorf("asked %v", asked)
	}
}

func TestServerAddress(t *testing.T) {
	for in, want := range map[string]string{"1.2.3.4": "1.2.3.4:53", "1.2.3.4:5353": "1.2.3.4:5353", "::1": "[::1]:53", "[::1]": "[::1]:53", "[::1]:54": "[::1]:54"} {
		if got := serverAddress(in); got != want {
			t.Errorf("serverAddress(%q) = %q, want %q", in, got, want)
		}
	}
}
