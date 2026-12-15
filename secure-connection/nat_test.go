package secureconnection

import (
	"testing"

	"github.com/PretendoNetwork/nex-go/v2"
	"github.com/PretendoNetwork/nex-go/v2/constants"
	"github.com/PretendoNetwork/nex-go/v2/types"
	common_globals "github.com/PretendoNetwork/nex-protocols-common-go/v2/globals"
	"github.com/PretendoNetwork/nex-protocols-common-go/v2/internal/rmctest"
)

func TestRegisterInheritsNATAndRecordsClass(t *testing.T) {
	endpoint := rmctest.NewPRUDPEndPoint()
	conn := rmctest.AttachPRUDPConnection(endpoint, 2001, 77, "203.0.113.60", 40000)
	defer common_globals.ClearPeerNAT(conn)

	proto := &CommonProtocol{endpoint: endpoint, allowInsecureRegisterMethod: true}
	pkt := rmctest.NewPRUDPPacket(conn)

	local := types.NewStationURL("prudp:/address=192.168.1.50;port=10000;type=1;natm=2;natf=2")
	if _, nexErr := proto.register(nil, pkt, 1, types.List[types.StationURL]{local}); nexErr != nil {
		t.Fatalf("register failed: %v", nexErr)
	}

	if len(conn.StationURLs) != 2 {
		t.Fatalf("got %d StationURLs, want 2", len(conn.StationURLs))
	}
	pub := conn.StationURLs[1]
	if !pub.IsPublic() {
		t.Fatalf("expected second station to be public")
	}
	natm, _ := pub.NATMapping()
	natf, _ := pub.NATFiltering()
	if natm != constants.EDMNATMapping || natf != constants.PDFNATFiltering {
		t.Fatalf("synthesized public station lost NAT: natm=%v natf=%v, want 2, 2", natm, natf)
	}
	if got := common_globals.PeerNATClass(conn); got != common_globals.NATStrict {
		t.Fatalf("PeerNATClass = %v, want strict", got)
	}
}

func TestRegisterExInheritsNATAndRecordsClass(t *testing.T) {
	endpoint := rmctest.NewPRUDPEndPoint()
	conn := rmctest.AttachPRUDPConnection(endpoint, 2002, 78, "203.0.113.61", 40001)
	defer common_globals.ClearPeerNAT(conn)

	proto := &CommonProtocol{
		endpoint: endpoint,
		ValidateLoginData: func(types.PID, types.DataHolder) *nex.Error {
			return nil
		},
	}
	pkt := rmctest.NewPRUDPPacket(conn)

	local := types.NewStationURL("prudp:/address=192.168.1.51;port=10000;type=1;natm=1;natf=18")
	if _, nexErr := proto.registerEx(nil, pkt, 1, types.List[types.StationURL]{local}, types.NewDataHolder()); nexErr != nil {
		t.Fatalf("registerEx failed: %v", nexErr)
	}

	if len(conn.StationURLs) != 2 {
		t.Fatalf("got %d StationURLs, want 2", len(conn.StationURLs))
	}
	pub := conn.StationURLs[1]
	natm, _ := pub.NATMapping()
	natf, _ := pub.NATFiltering()
	if natm != constants.EIMNATMapping || natf != constants.NATFilteringProperties(18) {
		t.Fatalf("synthesized public station lost NAT: natm=%v natf=%v, want 1, 18", natm, natf)
	}
	if got := common_globals.PeerNATClass(conn); got != common_globals.NATModerate {
		t.Fatalf("PeerNATClass = %v, want moderate", got)
	}
}

func TestReplaceURLPreservesRVCIDAndRecordsNATWithoutClobber(t *testing.T) {
	endpoint := rmctest.NewPRUDPEndPoint()
	conn := rmctest.AttachPRUDPConnection(endpoint, 2003, 99, "203.0.113.62", 40002)
	defer common_globals.ClearPeerNAT(conn)

	orig := types.NewStationURL("prudp:/address=203.0.113.62;port=40002;type=3;RVCID=99;natm=1;natf=1")
	conn.StationURLs = types.List[types.StationURL]{orig}
	common_globals.RecordPeerNAT(conn, 1, 1)

	proto := &CommonProtocol{endpoint: endpoint}
	pkt := rmctest.NewPRUDPPacket(conn)

	// Replacement lacks RVCID and upgrades NAT to strict (natm=2;natf=2).
	replacement := types.NewStationURL("prudp:/address=203.0.113.62;port=40003;type=3;natm=2;natf=2")
	if _, nexErr := proto.replaceURL(nil, pkt, 1, orig, replacement); nexErr != nil {
		t.Fatalf("replaceURL failed: %v", nexErr)
	}

	gotURL := conn.StationURLs[0]
	if rvcid, ok := gotURL.RVConnectionID(); !ok || rvcid != 99 {
		t.Fatalf("RVCID = %d (ok=%v), want 99 preserved", rvcid, ok)
	}
	if got := common_globals.PeerNATClass(conn); got != common_globals.NATStrict {
		t.Fatalf("PeerNATClass = %v, want strict", got)
	}

	// Second replacement with (0, 0) must not overwrite known strict NAT class or station NAT.
	unknownReplacement := types.NewStationURL("prudp:/address=203.0.113.62;port=40004;type=3;natm=0;natf=0")
	if _, nexErr := proto.replaceURL(nil, pkt, 2, gotURL, unknownReplacement); nexErr != nil {
		t.Fatalf("second replaceURL failed: %v", nexErr)
	}
	if got := common_globals.PeerNATClass(conn); got != common_globals.NATStrict {
		t.Fatalf("after unknown replaceURL PeerNATClass = %v, want strict", got)
	}
	if natm, _ := conn.StationURLs[0].NATMapping(); natm != constants.EDMNATMapping {
		t.Fatalf("station natm overwritten to %v, want 2", natm)
	}
	if rvcid, ok := conn.StationURLs[0].RVConnectionID(); !ok || rvcid != 99 {
		t.Fatalf("RVCID after second replace = %d (ok=%v), want 99", rvcid, ok)
	}
}
