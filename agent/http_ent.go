package agent

func init() {
	registerEndpoint("/v1/operator/area", (*HTTPServer).OperatorAreaGeneral)
	registerEndpoint("/v1/operator/area/", (*HTTPServer).OperatorAreaSpecific)
	registerEndpoint("/v1/operator/segment", (*HTTPServer).OperatorSegmentList)

}
