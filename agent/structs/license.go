//go:build consulent
// +build consulent

package structs

type StoredLicense struct {
	Valid  bool
	Signed string
	RaftIndex
}

type LicenseSetRequest struct {
	License *StoredLicense
	CAS     bool
}

type LicenseDeleteRequest struct {
	ModifyIndex uint64
}

type LicenseResetRequest struct {
	Datacenter string
	WriteRequest
}

type LicenseGetRequest struct {
	Datacenter string
	QueryOptions
}

func (req *LicenseGetRequest) RequestDatacenter() string {
	return req.Datacenter
}

type LicensePutRequest struct {
	Datacenter string
	License    string

	WriteRequest
}

func (req *LicensePutRequest) RequestDatacenter() string {
	return req.Datacenter
}

func (req *LicenseResetRequest) RequestDatacenter() string {
	return req.Datacenter
}
