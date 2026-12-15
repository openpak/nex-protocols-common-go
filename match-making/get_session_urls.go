package matchmaking

import (
	"slices"

	"github.com/PretendoNetwork/nex-go/v2"
	"github.com/PretendoNetwork/nex-go/v2/types"
	common_globals "github.com/PretendoNetwork/nex-protocols-common-go/v2/globals"
	"github.com/PretendoNetwork/nex-protocols-common-go/v2/match-making/database"
	match_making "github.com/PretendoNetwork/nex-protocols-go/v2/match-making"
)

func (commonProtocol *CommonProtocol) getSessionURLs(err error, packet nex.PacketInterface, callID uint32, gid types.UInt32) (*nex.RMCMessage, *nex.Error) {
	if err != nil {
		common_globals.Logger.Error(err.Error())
		return nil, nex.NewError(nex.ResultCodes.Core.InvalidArgument, "change_error")
	}

	commonProtocol.manager.Mutex.RLock()
	gathering, _, participants, _, nexError := database.FindGatheringByID(commonProtocol.manager, uint32(gid))
	if nexError != nil {
		commonProtocol.manager.Mutex.RUnlock()
		return nil, nexError
	}

	connection := packet.Sender().(*nex.PRUDPConnection)
	endpoint := connection.Endpoint().(*nex.PRUDPEndPoint)

	if !slices.Contains(participants, uint64(connection.PID())) {
		commonProtocol.manager.Mutex.RUnlock()
		return nil, nex.NewError(nex.ResultCodes.RendezVous.PermissionDenied, "change_error")
	}

	if !connection.PID().Equals(gathering.HostPID) && !connection.PID().Equals(gathering.OwnerPID) {
		peers := make([]uint64, 0, len(participants)+2)
		peers = append(peers, participants...)
		if gathering.HostPID != 0 {
			peers = append(peers, uint64(gathering.HostPID))
		}
		if gathering.OwnerPID != 0 {
			peers = append(peers, uint64(gathering.OwnerPID))
		}
		if !common_globals.CanPeerConnectToParticipants(endpoint, connection, common_globals.RemoveDuplicates(peers)) {
			commonProtocol.manager.Mutex.RUnlock()
			commonProtocol.manager.Mutex.Lock()
			database.EndGatheringParticipation(commonProtocol.manager, uint32(gid), connection, "")
			commonProtocol.manager.Mutex.Unlock()
			return nil, nex.NewError(nex.ResultCodes.RendezVous.SessionVoid, "incompatible NAT")
		}
	}

	host := endpoint.FindConnectionByPID(uint64(gathering.HostPID))

	commonProtocol.manager.Mutex.RUnlock()

	rmcResponseStream := nex.NewByteStreamOut(endpoint.LibraryVersions(), endpoint.ByteStreamSettings())

	// * If no host was found, return an empty list of station URLs
	if host == nil {
		common_globals.Logger.Error("Host client not found")
		stationURLs := types.NewList[types.StationURL]()
		stationURLs.WriteTo(rmcResponseStream)
	} else {
		host.StationURLs.WriteTo(rmcResponseStream)
	}

	rmcResponseBody := rmcResponseStream.Bytes()

	rmcResponse := nex.NewRMCSuccess(endpoint, rmcResponseBody)
	rmcResponse.ProtocolID = match_making.ProtocolID
	rmcResponse.MethodID = match_making.MethodGetSessionURLs
	rmcResponse.CallID = callID

	if commonProtocol.OnAfterGetSessionURLs != nil {
		go commonProtocol.OnAfterGetSessionURLs(packet, gid)
	}

	return rmcResponse, nil
}
