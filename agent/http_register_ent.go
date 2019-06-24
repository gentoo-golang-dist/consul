package agent

func init() {
	registerEndpoint("/v1/operator/area", []string{"GET", "POST"}, (*HTTPServer).OperatorAreaGeneral)
	registerEndpoint("/v1/operator/area/", []string{"GET", "PUT", "DELETE"}, (*HTTPServer).OperatorAreaSpecific)
	registerEndpoint("/v1/operator/segment", []string{"GET"}, (*HTTPServer).OperatorSegmentList)
	registerEndpoint("/v1/operator/license", []string{"GET", "PUT", "DELETE"}, (*HTTPServer).OperatorLicenseGeneral)
}
