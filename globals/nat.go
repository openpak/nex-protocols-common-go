package common_globals

import (
	"net"
	"strconv"
	"sync"

	"github.com/PretendoNetwork/nex-go/v2"
	"github.com/PretendoNetwork/nex-go/v2/types"
	match_making_types "github.com/PretendoNetwork/nex-protocols-go/v2/match-making/types"
	pqextended "github.com/PretendoNetwork/pq-extended"
)

// NATClass represents the coarse NAT traversal category of a peer.
type NATClass uint8

const (
	NATUnknown NATClass = iota
	NATOpen
	NATModerate
	NATStrict
)

// String returns a human-readable label for the NAT class.
func (c NATClass) String() string {
	switch c {
	case NATOpen:
		return "open"
	case NATModerate:
		return "moderate"
	case NATStrict:
		return "strict"
	default:
		return "unknown"
	}
}

var (
	peerNATMu    sync.RWMutex
	peerNATStore = make(map[*nex.PRUDPConnection]NATClass)
)

// ClassifyNAT classifies NEX/Pia natm (mapping) and natf (filtering) values.
// Upper Pia flag bits on natf are masked (& 0x0f), and natm == 0 is never classified as open.
func ClassifyNAT(natm, natf uint32) NATClass {
	f := natf & 0x0f
	switch {
	case natm >= 2:
		return NATStrict
	case natm == 1 && f == 1:
		return NATOpen
	case natm == 1 && f >= 2:
		return NATModerate
	case natm == 0 && f >= 2:
		return NATModerate
	default:
		return NATUnknown
	}
}

func stationNATParam(station types.StationURL, name string) (uint32, bool) {
	raw, ok := station.ParamValue(name)
	if !ok {
		return 0, false
	}
	v, err := strconv.ParseUint(raw, 10, 32)
	if err != nil {
		return 0, false
	}
	return uint32(v), true
}

// ClassifyStationURL extracts natm/natf from a StationURL and returns its NATClass.
func ClassifyStationURL(station types.StationURL) NATClass {
	natm, okM := stationNATParam(station, "natm")
	natf, okF := stationNATParam(station, "natf")
	if !okM && !okF {
		return NATUnknown
	}
	return ClassifyNAT(natm, natf)
}

// RecordPeerNATClass stores a known NAT class for a connection.
// Unknown values never overwrite an already-known NAT class.
func RecordPeerNATClass(connection *nex.PRUDPConnection, class NATClass) {
	if connection == nil || class == NATUnknown {
		return
	}
	peerNATMu.Lock()
	peerNATStore[connection] = class
	peerNATMu.Unlock()
}

// RecordPeerNAT classifies (natm, natf) and records it for the connection if known.
func RecordPeerNAT(connection *nex.PRUDPConnection, natm, natf uint32) NATClass {
	class := ClassifyNAT(natm, natf)
	RecordPeerNATClass(connection, class)
	return class
}

// RecordPeerNATFromStationURL classifies a StationURL and records it for the connection if known.
func RecordPeerNATFromStationURL(connection *nex.PRUDPConnection, station types.StationURL) NATClass {
	class := ClassifyStationURL(station)
	RecordPeerNATClass(connection, class)
	return class
}

// ClearPeerNAT removes any stored NAT state for a disconnected connection.
func ClearPeerNAT(connection *nex.PRUDPConnection) {
	if connection == nil {
		return
	}
	peerNATMu.Lock()
	delete(peerNATStore, connection)
	peerNATMu.Unlock()
}

// PeerNATClass returns the recorded NAT class for a connection, falling back to
// inspecting its registered StationURLs when nothing has been recorded yet.
func PeerNATClass(connection *nex.PRUDPConnection) NATClass {
	if connection == nil {
		return NATUnknown
	}
	peerNATMu.RLock()
	class := peerNATStore[connection]
	peerNATMu.RUnlock()
	if class != NATUnknown {
		return class
	}
	for _, station := range connection.StationURLs {
		if c := ClassifyStationURL(station); c != NATUnknown {
			return c
		}
	}
	return NATUnknown
}

// NATClassesCompatible reports whether two peers with the given NAT classes can
// traverse NAT to each other. Strict x Strict and Strict x Moderate are refused;
// unknown fails open.
func NATClassesCompatible(a, b NATClass) bool {
	if a == NATStrict && (b == NATStrict || b == NATModerate) {
		return false
	}
	if b == NATStrict && (a == NATStrict || a == NATModerate) {
		return false
	}
	return true
}

func isRFC1918(ip net.IP) bool {
	v4 := ip.To4()
	if v4 == nil {
		return false
	}
	switch {
	case v4[0] == 10:
		return true
	case v4[0] == 172 && v4[1] >= 16 && v4[1] <= 31:
		return true
	case v4[0] == 192 && v4[1] == 168:
		return true
	default:
		return false
	}
}

func addrIP(addr net.Addr) net.IP {
	switch a := addr.(type) {
	case *net.UDPAddr:
		return a.IP
	case *net.TCPAddr:
		return a.IP
	default:
		return nil
	}
}

func peerPublicIP(connection *nex.PRUDPConnection) net.IP {
	if connection == nil {
		return nil
	}
	if connection.Socket != nil && connection.Socket.Address != nil {
		if ip := addrIP(connection.Socket.Address); ip != nil && !ip.IsUnspecified() {
			return ip
		}
	}
	for _, station := range connection.StationURLs {
		if !station.IsPublic() {
			continue
		}
		if raw, ok := station.Address(); ok {
			if ip := net.ParseIP(raw); ip != nil && !ip.IsUnspecified() {
				return ip
			}
		}
	}
	return nil
}

func peerLANSubnets24(connection *nex.PRUDPConnection) [][3]byte {
	if connection == nil {
		return nil
	}
	var subnets [][3]byte
	for _, station := range connection.StationURLs {
		if station.IsPublic() {
			continue
		}
		raw, ok := station.Address()
		if !ok {
			continue
		}
		ip := net.ParseIP(raw)
		if ip == nil || !isRFC1918(ip) {
			continue
		}
		v4 := ip.To4()
		subnets = append(subnets, [3]byte{v4[0], v4[1], v4[2]})
	}
	return subnets
}

// SameLANPeers reports whether two peers share the same public IP and have local
// StationURLs on the same /24 RFC1918 LAN subnet.
func SameLANPeers(a, b *nex.PRUDPConnection) bool {
	if a == nil || b == nil {
		return false
	}
	pubA := peerPublicIP(a)
	pubB := peerPublicIP(b)
	if pubA == nil || pubB == nil || !pubA.Equal(pubB) {
		return false
	}
	lanA := peerLANSubnets24(a)
	if len(lanA) == 0 {
		return false
	}
	lanB := peerLANSubnets24(b)
	if len(lanB) == 0 {
		return false
	}
	for _, sa := range lanA {
		for _, sb := range lanB {
			if sa == sb {
				return true
			}
		}
	}
	return false
}

// PeersNATCompatible reports whether two connected peers are expected to be able
// to connect directly. Same-LAN peers are always compatible; unknown NAT fails open.
func PeersNATCompatible(a, b *nex.PRUDPConnection) bool {
	if a == nil || b == nil {
		return true
	}
	if a == b || (a.PID() != 0 && a.PID().Equals(b.PID())) {
		return true
	}
	if SameLANPeers(a, b) {
		return true
	}
	return NATClassesCompatible(PeerNATClass(a), PeerNATClass(b))
}

// CanPeerConnectToParticipants reports whether joiner is NAT-compatible with every
// online participant in participantPIDs.
func CanPeerConnectToParticipants(endpoint *nex.PRUDPEndPoint, joiner *nex.PRUDPConnection, participantPIDs []uint64) bool {
	if endpoint == nil || joiner == nil {
		return true
	}
	for _, pid := range participantPIDs {
		if pid == 0 || types.NewPID(pid).Equals(joiner.PID()) {
			continue
		}
		peer := endpoint.FindConnectionByPID(pid)
		if peer == nil {
			continue
		}
		if !PeersNATCompatible(joiner, peer) {
			return false
		}
	}
	return true
}

// CanJoinGatheringNAT checks whether joinerPID is NAT-compatible with the current
// participants (and host/owner) of gathering.
func CanJoinGatheringNAT(manager *MatchmakingManager, joinerPID types.PID, gathering match_making_types.Gathering) bool {
	if manager == nil || manager.Endpoint == nil {
		return true
	}
	joiner := manager.Endpoint.FindConnectionByPID(uint64(joinerPID))
	if joiner == nil {
		return true
	}

	var pids []uint64
	if manager.Database != nil && gathering.ID != 0 {
		var dbParticipants []uint64
		if err := manager.Database.QueryRow(`SELECT participants FROM matchmaking.gatherings WHERE id=$1 AND registered=true`, uint32(gathering.ID)).Scan(pqextended.Array(&dbParticipants)); err == nil {
			pids = append(pids, dbParticipants...)
		}
	}
	if gathering.HostPID != 0 {
		pids = append(pids, uint64(gathering.HostPID))
	}
	if gathering.OwnerPID != 0 {
		pids = append(pids, uint64(gathering.OwnerPID))
	}

	return CanPeerConnectToParticipants(manager.Endpoint, joiner, RemoveDuplicates(pids))
}
