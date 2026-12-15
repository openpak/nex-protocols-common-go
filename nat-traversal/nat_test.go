package nattraversal

import (
	"testing"

	"github.com/PretendoNetwork/nex-go/v2/constants"
	"github.com/PretendoNetwork/nex-go/v2/types"
	common_globals "github.com/PretendoNetwork/nex-protocols-common-go/v2/globals"
	"github.com/PretendoNetwork/nex-protocols-common-go/v2/internal/rmctest"
)

func TestReportNATPropertiesUpdatesBothURLsAndNeverOverwritesWithZero(t *testing.T) {
	endpoint := rmctest.NewPRUDPEndPoint()
	conn := rmctest.AttachPRUDPConnection(endpoint, 1001, 42, "203.0.113.50", 30000)
	defer common_globals.ClearPeerNAT(conn)

	local := types.NewStationURL("prudp:/address=192.168.1.10;port=10000;type=2;natm=0;natf=0")
	pub := types.NewStationURL("prudp:/address=203.0.113.50;port=30000;type=3;natm=0;natf=0")
	conn.StationURLs = types.List[types.StationURL]{local, pub}

	proto := &CommonProtocol{endpoint: endpoint}
	pkt := rmctest.NewPRUDPPacket(conn)

	// Report moderate with upper Pia flag bit set (0x12 -> natf&0xf == 2).
	if _, nexErr := proto.reportNATProperties(nil, pkt, 1, 1, 0x12, 15); nexErr != nil {
		t.Fatalf("reportNATProperties(1, 0x12) failed: %v", nexErr)
	}

	if got := common_globals.PeerNATClass(conn); got != common_globals.NATModerate {
		t.Fatalf("PeerNATClass = %v, want moderate", got)
	}

	for i, s := range conn.StationURLs {
		natm, okM := s.NATMapping()
		natf, okF := s.NATFiltering()
		if !okM || !okF || natm != constants.EIMNATMapping || natf != constants.NATFilteringProperties(0x12) {
			t.Fatalf("station[%d] (public=%v): natm=%v natf=%v, want 1, 0x12", i, s.IsPublic(), natm, natf)
		}
		if rvcid, ok := s.RVConnectionID(); !ok || rvcid != 42 {
			t.Fatalf("station[%d]: RVCID = %d (ok=%v), want 42", i, rvcid, ok)
		}
	}

	// Reporting (0, 0) must NOT overwrite either the NAT store or the known StationURL values.
	if _, nexErr := proto.reportNATProperties(nil, pkt, 2, 0, 0, 15); nexErr != nil {
		t.Fatalf("reportNATProperties(0, 0) failed: %v", nexErr)
	}

	if got := common_globals.PeerNATClass(conn); got != common_globals.NATModerate {
		t.Fatalf("after (0,0) PeerNATClass = %v, want moderate", got)
	}
	for i, s := range conn.StationURLs {
		natm, _ := s.NATMapping()
		natf, _ := s.NATFiltering()
		if natm != constants.EIMNATMapping || natf != constants.NATFilteringProperties(0x12) {
			t.Fatalf("after (0,0) station[%d] overwritten: natm=%v natf=%v", i, natm, natf)
		}
	}
}

func TestRequestProbeInitiationExtRecordsPeerNAT(t *testing.T) {
	endpoint := rmctest.NewPRUDPEndPoint()
	conn := rmctest.AttachPRUDPConnection(endpoint, 1002, 43, "203.0.113.51", 30001)
	defer common_globals.ClearPeerNAT(conn)

	proto := &CommonProtocol{endpoint: endpoint}
	pkt := rmctest.NewPRUDPPacket(conn)

	// Empty target list so no socket send occurs; stationToProbe carries strict NAT.
	if _, nexErr := proto.requestProbeInitiationExt(nil, pkt, 1, nil, "prudp:/address=203.0.113.51;port=30001;type=3;natm=2;natf=2"); nexErr != nil {
		t.Fatalf("requestProbeInitiationExt failed: %v", nexErr)
	}
	if got := common_globals.PeerNATClass(conn); got != common_globals.NATStrict {
		t.Fatalf("PeerNATClass = %v, want strict", got)
	}

	// Subsequent unknown stationToProbe must not erase known strict class.
	if _, nexErr := proto.requestProbeInitiationExt(nil, pkt, 2, nil, "prudp:/address=203.0.113.51;port=30001;type=3;natm=0;natf=0"); nexErr != nil {
		t.Fatalf("second requestProbeInitiationExt failed: %v", nexErr)
	}
	if got := common_globals.PeerNATClass(conn); got != common_globals.NATStrict {
		t.Fatalf("after unknown probe PeerNATClass = %v, want strict", got)
	}
}
