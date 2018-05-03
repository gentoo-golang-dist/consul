package license

type SignedLicense struct {
   // this is the signed license blob
   License string
   
   // CreateIndex/ModifyIndex store the create/modify indexes of the license
   CreateIndex uint64
   ModifyIndex uint64
}