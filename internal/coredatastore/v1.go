package coredatastore

import (
	"math"

	nex "github.com/PretendoNetwork/nex-go/v2"
	"github.com/PretendoNetwork/nex-go/v2/types"
	datastore "github.com/PretendoNetwork/nex-protocols-go/v2/datastore"
	ds "github.com/PretendoNetwork/nex-protocols-go/v2/datastore/types"
)

// InstallV1Transfers opts older clients into the 32-bit transfer methods.
func (s *Store) InstallV1Transfers(p datastore.Interface) {
	p.SetHandlerPreparePostObjectV1(s.preparePostV1)
	p.SetHandlerCompletePostObjectV1(s.completePostV1)
	p.SetHandlerPrepareGetObjectV1(s.prepareGetV1)
}

func postFromV1(v ds.DataStorePreparePostParamV1) ds.DataStorePreparePostParam {
	p := ds.NewDataStorePreparePostParam()
	p.Size, p.Name, p.DataType, p.MetaBinary = v.Size, v.Name, v.DataType, v.MetaBinary
	p.Permission, p.DelPermission, p.Flag = v.Permission, v.DelPermission, v.Flag
	p.Period, p.ReferDataID, p.Tags, p.RatingInitParams = v.Period, v.ReferDataID, v.Tags, v.RatingInitParams
	// V1 has no persistence slot. A zero value would retire the owner's slot 0.
	p.PersistenceInitParam.PersistenceSlotID = noPersistenceSlot
	return p
}

func postInfoV1(info ds.DataStoreReqPostInfo) (ds.DataStoreReqPostInfoV1, *nex.Error) {
	out := ds.NewDataStoreReqPostInfoV1()
	if info.DataID > math.MaxUint32 {
		return out, nex.NewError(nex.ResultCodes.DataStore.Unknown, "object ID exceeds V1 range")
	}
	out.DataID, out.URL = types.UInt32(info.DataID), info.URL
	out.RequestHeaders, out.FormFields, out.RootCACert = info.RequestHeaders, info.FormFields, info.RootCACert
	return out, nil
}

func (s *Store) preparePostV1(err error, packet nex.PacketInterface, id uint32, v ds.DataStorePreparePostParamV1) (*nex.RMCMessage, *nex.Error) {
	if err != nil {
		return nil, decodeErr(err)
	}
	info, ne := s.PreparePost(caller(packet), postFromV1(v))
	if ne != nil {
		return nil, ne
	}
	out, ne := postInfoV1(info)
	if ne != nil {
		return nil, ne
	}
	return reply(packet, id, datastore.MethodPreparePostObjectV1, func(o *nex.ByteStreamOut) { out.WriteTo(o) }), nil
}

func (s *Store) completePostV1(err error, packet nex.PacketInterface, id uint32, v ds.DataStoreCompletePostParamV1) (*nex.RMCMessage, *nex.Error) {
	if err != nil {
		return nil, decodeErr(err)
	}
	p := ds.NewDataStoreCompletePostParam()
	p.DataID, p.IsSuccess = types.UInt64(v.DataID), v.IsSuccess
	if ne := s.CompletePost(caller(packet), p); ne != nil {
		return nil, ne
	}
	return reply(packet, id, datastore.MethodCompletePostObjectV1, nil), nil
}

func (s *Store) prepareGetV1(err error, packet nex.PacketInterface, id uint32, v ds.DataStorePrepareGetParamV1) (*nex.RMCMessage, *nex.Error) {
	if err != nil {
		return nil, decodeErr(err)
	}
	if v.DataID == 0 {
		return nil, notFound("V1 requires an object ID")
	}
	p := ds.NewDataStorePrepareGetParam()
	p.DataID, p.LockID = types.UInt64(v.DataID), v.LockID
	info, ne := s.PrepareGet(caller(packet), p)
	if ne != nil {
		return nil, ne
	}
	out := ds.NewDataStoreReqGetInfoV1()
	out.URL, out.RequestHeaders, out.Size, out.RootCACert = info.URL, info.RequestHeaders, info.Size, info.RootCACert
	return reply(packet, id, datastore.MethodPrepareGetObjectV1, func(o *nex.ByteStreamOut) { out.WriteTo(o) }), nil
}
