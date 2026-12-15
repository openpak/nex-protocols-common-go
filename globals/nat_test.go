package common_globals

import (
	"net"
	"testing"

	"github.com/PretendoNetwork/nex-go/v2"
	"github.com/PretendoNetwork/nex-go/v2/types"
	match_making_types "github.com/PretendoNetwork/nex-protocols-go/v2/match-making/types"
)

func TestClassifyNAT(t *testing.T) {
	cases := []struct {
		name string
		natm uint32
		natf uint32
		want NATClass
	}{
		{"unknown zero", 0, 0, NATUnknown},
		{"natm=0 natf=1 never open", 0, 1, NATUnknown},
		{"natm=0 natf=2 moderate", 0, 2, NATModerate},
		{"natm=0 natf=3 moderate", 0, 3, NATModerate},
		{"natm=0 pia flag + 0 unknown", 0, 0x10, NATUnknown},
		{"natm=0 pia flag + 2 moderate", 0, 0x12, NATModerate},
		{"natm=1 natf=0 unknown", 1, 0, NATUnknown},
		{"natm=1 natf=1 open", 1, 1, NATOpen},
		{"natm=1 pia flag + 1 open", 1, 0x11, NATOpen},
		{"natm=1 pia flag + 2 moderate", 1, 0x12, NATModerate},
		{"natm=1 natf=3 moderate", 1, 3, NATModerate},
		{"natm=2 natf=0 strict", 2, 0, NATStrict},
		{"natm=2 natf=1 strict", 2, 1, NATStrict},
		{"natm=2 natf=2 strict", 2, 2, NATStrict},
		{"natm=3 natf=1 strict", 3, 1, NATStrict},
		{"natm=2 pia flag + 0 strict", 2, 0x20, NATStrict},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := ClassifyNAT(tc.natm, tc.natf); got != tc.want {
				t.Fatalf("ClassifyNAT(%d, 0x%x) = %v, want %v", tc.natm, tc.natf, got, tc.want)
			}
		})
	}
}

func TestRecordPeerNATNeverOverwritesWithUnknown(t *testing.T) {
	conn := nex.NewPRUDPConnection(nil)
	defer ClearPeerNAT(conn)

	if got := PeerNATClass(conn); got != NATUnknown {
		t.Fatalf("initial PeerNATClass = %v, want unknown", got)
	}

	RecordPeerNAT(conn, 2, 2)
	if got := PeerNATClass(conn); got != NATStrict {
		t.Fatalf("after strict = %v, want strict", got)
	}

	// Reporting (0, 0) or (0, 1) must NOT overwrite a known NAT class.
	RecordPeerNAT(conn, 0, 0)
	RecordPeerNAT(conn, 0, 1)
	if got := PeerNATClass(conn); got != NATStrict {
		t.Fatalf("after unknown report = %v, want strict", got)
	}

	// Updating to another known class succeeds.
	RecordPeerNAT(conn, 1, 0x11)
	if got := PeerNATClass(conn); got != NATOpen {
		t.Fatalf("after open update = %v, want open", got)
	}

	ClearPeerNAT(conn)
	if got := PeerNATClass(conn); got != NATUnknown {
		t.Fatalf("after clear = %v, want unknown", got)
	}
}

func TestNATClassesCompatibleMatrix(t *testing.T) {
	classes := []NATClass{NATUnknown, NATOpen, NATModerate, NATStrict}
	for _, a := range classes {
		for _, b := range classes {
			want := true
			if (a == NATStrict && (b == NATStrict || b == NATModerate)) ||
				(b == NATStrict && (a == NATStrict || a == NATModerate)) {
				want = false
			}
			if got := NATClassesCompatible(a, b); got != want {
				t.Errorf("NATClassesCompatible(%v, %v) = %v, want %v", a, b, got, want)
			}
		}
	}
}

func makePeer(pid uint64, pubIP, lanIP string, natm, natf uint32) *nex.PRUDPConnection {
	sock := nex.NewSocketConnection(nil, &net.UDPAddr{IP: net.ParseIP(pubIP), Port: 12345}, nil)
	conn := nex.NewPRUDPConnection(sock)
	conn.SetPID(types.NewPID(pid))
	conn.ConnectionState = nex.StateConnected
	if lanIP != "" {
		local := types.NewStationURL(types.String("prudp:/address=" + lanIP + ";port=10000;type=1;natm=0;natf=0"))
		conn.StationURLs = append(conn.StationURLs, local)
	}
	pub := types.NewStationURL(types.String("prudp:/address=" + pubIP + ";port=12345;type=3;natm=0;natf=0"))
	conn.StationURLs = append(conn.StationURLs, pub)
	RecordPeerNAT(conn, natm, natf)
	return conn
}

func TestSameLANPeersOverrideStrictStrict(t *testing.T) {
	a := makePeer(10, "203.0.113.5", "192.168.1.10", 2, 2)
	bSameLAN := makePeer(11, "203.0.113.5", "192.168.1.42", 2, 2)
	cDiffSubnet := makePeer(12, "203.0.113.5", "192.168.2.42", 2, 2)
	dDiffPub := makePeer(13, "203.0.113.9", "192.168.1.42", 2, 2)
	eNonRFC1918 := makePeer(14, "203.0.113.5", "198.51.100.10", 2, 2)
	defer func() {
		ClearPeerNAT(a)
		ClearPeerNAT(bSameLAN)
		ClearPeerNAT(cDiffSubnet)
		ClearPeerNAT(dDiffPub)
		ClearPeerNAT(eNonRFC1918)
	}()

	if !SameLANPeers(a, bSameLAN) || !PeersNATCompatible(a, bSameLAN) {
		t.Fatalf("expected same public IP + same /24 RFC1918 peers to be compatible")
	}
	if SameLANPeers(a, cDiffSubnet) || PeersNATCompatible(a, cDiffSubnet) {
		t.Fatalf("expected different /24 subnet strict peers to be incompatible")
	}
	if SameLANPeers(a, dDiffPub) || PeersNATCompatible(a, dDiffPub) {
		t.Fatalf("expected different public IP strict peers to be incompatible")
	}
	if SameLANPeers(a, eNonRFC1918) || PeersNATCompatible(a, eNonRFC1918) {
		t.Fatalf("expected non-RFC1918 local IP strict peers to be incompatible")
	}
}

func TestCanJoinMatchmakeSessionNATGate(t *testing.T) {
	endpoint := nex.NewPRUDPEndPoint(1)
	manager := NewMatchmakingManager(endpoint, nil)

	host := makePeer(100, "203.0.113.10", "10.0.0.5", 1, 2) // moderate
	strictJoiner := makePeer(200, "198.51.100.20", "192.168.1.5", 2, 2)
	openJoiner := makePeer(201, "198.51.100.21", "192.168.1.6", 1, 1)
	unknownJoiner := makePeer(202, "198.51.100.22", "192.168.1.7", 0, 0)
	defer func() {
		ClearPeerNAT(host)
		ClearPeerNAT(strictJoiner)
		ClearPeerNAT(openJoiner)
		ClearPeerNAT(unknownJoiner)
	}()

	endpoint.Connections.Set("host", host)
	endpoint.Connections.Set("strict", strictJoiner)
	endpoint.Connections.Set("open", openJoiner)
	endpoint.Connections.Set("unknown", unknownJoiner)

	session := match_making_types.NewMatchmakeSession()
	session.OpenParticipation = true
	session.Gathering.ID = 77
	session.Gathering.HostPID = host.PID()
	session.Gathering.OwnerPID = host.PID()

	if err := CanJoinMatchmakeSession(manager, strictJoiner.PID(), session); err == nil {
		t.Fatalf("expected strict joiner to be rejected from moderate host room")
	} else if err.ResultCode != nex.NewError(nex.ResultCodes.RendezVous.SessionVoid, "").ResultCode {
		t.Fatalf("got error code 0x%x, want SessionVoid", err.ResultCode)
	}

	if err := CanJoinMatchmakeSession(manager, openJoiner.PID(), session); err != nil {
		t.Fatalf("expected open joiner to be allowed, got %v", err)
	}

	if err := CanJoinMatchmakeSession(manager, unknownJoiner.PID(), session); err != nil {
		t.Fatalf("expected unknown joiner to fail-open, got %v", err)
	}
}
