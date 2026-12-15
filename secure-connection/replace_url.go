package secureconnection

import (
	"github.com/PretendoNetwork/nex-go/v2"
	"github.com/PretendoNetwork/nex-go/v2/types"
	secure_connection "github.com/PretendoNetwork/nex-protocols-go/v2/secure-connection"

	common_globals "github.com/PretendoNetwork/nex-protocols-common-go/v2/globals"
)

func (commonProtocol *CommonProtocol) replaceURL(err error, packet nex.PacketInterface, callID uint32, target types.StationURL, url types.StationURL) (*nex.RMCMessage, *nex.Error) {
	if err != nil {
		common_globals.Logger.Error(err.Error())
		return nil, nex.NewError(nex.ResultCodes.Core.InvalidArgument, err.Error())
	}

	connection := packet.Sender().(*nex.PRUDPConnection)
	endpoint := connection.Endpoint()

	for i, station := range connection.StationURLs {
		currentStationAddress, currentStationAddressOk := station.Address()
		currentStationPort, currentStationPortOk := station.PortNumber()
		oldStationAddress, oldStationAddressOk := target.Address()
		oldStationPort, oldStationPortOk := target.PortNumber()

		if currentStationAddressOk && currentStationPortOk && oldStationAddressOk && oldStationPortOk {
			if currentStationAddress == oldStationAddress && currentStationPort == oldStationPort {
				// * This fixes Minecraft, but is obviously incorrect
				// TODO - What are we really meant to do here?
				newStation := url.Copy().(types.StationURL)

				newStation.SetPrincipalID(connection.PID())
				if rvcid, ok := newStation.RVConnectionID(); !ok || rvcid == 0 {
					if prevRVCID, prevOK := station.RVConnectionID(); prevOK && prevRVCID != 0 {
						newStation.SetRVConnectionID(prevRVCID)
					} else if connection.ID != 0 {
						newStation.SetRVConnectionID(connection.ID)
					}
				}
				if common_globals.ClassifyStationURL(newStation) == common_globals.NATUnknown && common_globals.ClassifyStationURL(station) != common_globals.NATUnknown {
					if natm, ok := station.NATMapping(); ok {
						newStation.SetNATMapping(natm)
					}
					if natf, ok := station.NATFiltering(); ok {
						newStation.SetNATFiltering(natf)
					}
				}

				connection.StationURLs[i] = newStation
			}
		}
	}

	common_globals.RecordPeerNATFromStationURL(connection, url)

	rmcResponse := nex.NewRMCSuccess(endpoint, nil)
	rmcResponse.ProtocolID = secure_connection.ProtocolID
	rmcResponse.MethodID = secure_connection.MethodReplaceURL
	rmcResponse.CallID = callID

	if commonProtocol.OnAfterReplaceURL != nil {
		go commonProtocol.OnAfterReplaceURL(packet, target, url)
	}

	return rmcResponse, nil
}
