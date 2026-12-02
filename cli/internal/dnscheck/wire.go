package dnscheck

import (
	"bufio"
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"math/rand"
	"net"
	"os"
	"strings"
	"time"
)

const (
	typeA     = 1
	typeNS    = 2
	typeCNAME = 5
	typeAAAA  = 28
)

var typeNames = map[int]string{typeA: "A", typeNS: "Ns", typeCNAME: "Cname", typeAAAA: "AAAA"}

var rcodeNames = map[int]string{1: "EFORMERR", 2: "ESERVFAIL", 4: "ENOTIMP", 5: "EREFUSED"}

// queryTimeout is how long each query waits, once: Node's resolver here has a two second timeout and one try.
var queryTimeout = 2 * time.Second

type dnsError struct {
	op, code, name string
}

func (e *dnsError) Error() string { return fmt.Sprintf("%s %s %s", e.op, e.code, e.name) }

func encodeName(name string) ([]byte, error) {
	var out []byte
	name = strings.TrimSuffix(name, ".")
	if name != "" {
		for _, label := range strings.Split(name, ".") {
			if label == "" || len(label) > 63 {
				return nil, errors.New("bad name")
			}
			out = append(out, byte(len(label)))
			out = append(out, label...)
		}
	}
	return append(out, 0), nil
}

func buildQuery(id uint16, name string, qtype int) ([]byte, error) {
	encoded, err := encodeName(name)
	if err != nil {
		return nil, err
	}
	msg := make([]byte, 12, 12+len(encoded)+4)
	binary.BigEndian.PutUint16(msg[0:], id)
	binary.BigEndian.PutUint16(msg[2:], 0x0100) // recursion desired
	binary.BigEndian.PutUint16(msg[4:], 1)
	msg = append(msg, encoded...)
	return binary.BigEndian.AppendUint16(binary.BigEndian.AppendUint16(msg, uint16(qtype)), 1), nil
}

// readName reads a possibly compressed name starting at offset; next is the offset after it in the record.
func readName(msg []byte, offset int) (name string, next int, err error) {
	var labels []string
	next = -1
	for hops := 0; ; hops++ {
		if offset >= len(msg) || hops > 64 {
			return "", 0, errors.New("bad name")
		}
		length := int(msg[offset])
		switch {
		case length == 0:
			if next < 0 {
				next = offset + 1
			}
			return strings.Join(labels, "."), next, nil
		case length&0xc0 == 0xc0:
			if offset+1 >= len(msg) {
				return "", 0, errors.New("bad name")
			}
			if next < 0 {
				next = offset + 2
			}
			offset = int(binary.BigEndian.Uint16(msg[offset:]) & 0x3fff)
		default:
			if offset+1+length > len(msg) {
				return "", 0, errors.New("bad name")
			}
			labels = append(labels, string(msg[offset+1:offset+1+length]))
			offset += 1 + length
		}
	}
}

type response struct {
	rcode     int
	truncated bool
	// records by type: the text of each A, AAAA, CNAME or NS record.
	records map[int][]string
}

func parseResponse(msg []byte, id uint16) (*response, error) {
	if len(msg) < 12 || binary.BigEndian.Uint16(msg) != id {
		return nil, errors.New("bad response")
	}
	flags := binary.BigEndian.Uint16(msg[2:])
	out := &response{rcode: int(flags & 0xf), truncated: flags&0x200 != 0, records: map[int][]string{}}
	questions, answers := int(binary.BigEndian.Uint16(msg[4:])), int(binary.BigEndian.Uint16(msg[6:]))
	offset := 12
	for i := 0; i < questions; i++ {
		_, next, err := readName(msg, offset)
		if err != nil {
			return nil, err
		}
		offset = next + 4
	}
	for i := 0; i < answers; i++ {
		_, next, err := readName(msg, offset)
		if err != nil || next+10 > len(msg) {
			return nil, errors.New("bad response")
		}
		rtype := int(binary.BigEndian.Uint16(msg[next:]))
		length := int(binary.BigEndian.Uint16(msg[next+8:]))
		data := next + 10
		if data+length > len(msg) {
			return nil, errors.New("bad response")
		}
		switch rtype {
		case typeA:
			if length == 4 {
				out.records[typeA] = append(out.records[typeA], net.IP(msg[data:data+4]).String())
			}
		case typeAAAA:
			if length == 16 {
				out.records[typeAAAA] = append(out.records[typeAAAA], net.IP(msg[data:data+16]).String())
			}
		case typeCNAME, typeNS:
			target, _, err := readName(msg, data)
			if err != nil {
				return nil, err
			}
			out.records[rtype] = append(out.records[rtype], target)
		}
		offset = data + length
	}
	return out, nil
}

func exchange(ctx context.Context, server string, query []byte, id uint16) (*response, error) {
	deadline := time.Now().Add(queryTimeout)
	ctx, cancel := context.WithDeadline(ctx, deadline)
	defer cancel()
	var d net.Dialer
	conn, err := d.DialContext(ctx, "udp", server)
	if err != nil {
		return nil, err
	}
	defer conn.Close()
	_ = conn.SetDeadline(deadline)
	if _, err := conn.Write(query); err != nil {
		return nil, err
	}
	buf := make([]byte, 4096)
	n, err := conn.Read(buf)
	if err != nil {
		return nil, err
	}
	reply, err := parseResponse(buf[:n], id)
	if err != nil || !reply.truncated {
		return reply, err
	}
	tcp, err := d.DialContext(ctx, "tcp", server)
	if err != nil {
		return nil, err
	}
	defer tcp.Close()
	_ = tcp.SetDeadline(deadline)
	framed := binary.BigEndian.AppendUint16(nil, uint16(len(query)))
	if _, err := tcp.Write(append(framed, query...)); err != nil {
		return nil, err
	}
	var length [2]byte
	if _, err := readFull(tcp, length[:]); err != nil {
		return nil, err
	}
	body := make([]byte, binary.BigEndian.Uint16(length[:]))
	if _, err := readFull(tcp, body); err != nil {
		return nil, err
	}
	return parseResponse(body, id)
}

func readFull(conn net.Conn, buf []byte) (int, error) {
	total := 0
	for total < len(buf) {
		n, err := conn.Read(buf[total:])
		total += n
		if err != nil {
			return total, err
		}
	}
	return total, nil
}

// nodeCode is what Node names a failure of a query.
func nodeCode(err error) string {
	var netErr net.Error
	switch {
	case errors.As(err, &netErr) && netErr.Timeout(), errors.Is(err, context.DeadlineExceeded):
		return "ETIMEOUT"
	case strings.Contains(err.Error(), "refused"):
		return "ECONNREFUSED"
	}
	return "EBADRESP"
}

// resolve asks the servers in turn, once each, and returns the records of the type; none for a name without them.
func resolve(ctx context.Context, servers []string, name string, qtype int) ([]string, error) {
	op := "query" + typeNames[qtype]
	if len(servers) == 0 {
		return nil, &dnsError{op, "ECONNREFUSED", name}
	}
	id := uint16(rand.Intn(65536))
	query, err := buildQuery(id, name, qtype)
	if err != nil {
		return nil, &dnsError{op, "EBADNAME", name}
	}
	var last error
	for _, server := range servers {
		reply, err := exchange(ctx, server, query, id)
		if err != nil {
			last = &dnsError{op, nodeCode(err), name}
			continue
		}
		switch reply.rcode {
		case 0:
			return reply.records[qtype], nil
		case 3:
			return nil, nil
		}
		code := rcodeNames[reply.rcode]
		if code == "" {
			code = "EBADRESP"
		}
		last = &dnsError{op, code, name}
	}
	return nil, last
}

// systemServers are the name servers in /etc/resolv.conf, as host:port.
func systemServers() []string {
	file, err := os.Open("/etc/resolv.conf")
	if err != nil {
		return nil
	}
	defer file.Close()
	var servers []string
	scanner := bufio.NewScanner(file)
	for scanner.Scan() {
		fields := strings.Fields(scanner.Text())
		if len(fields) >= 2 && fields[0] == "nameserver" {
			servers = append(servers, net.JoinHostPort(strings.SplitN(fields[1], "%", 2)[0], "53"))
		}
	}
	return servers
}

func serverAddress(server string) string {
	if _, _, err := net.SplitHostPort(server); err == nil {
		return server
	}
	return net.JoinHostPort(strings.Trim(server, "[]"), "53")
}
