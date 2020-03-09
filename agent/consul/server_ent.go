// +build consulent

package consul

func init() {
	registerEndpoint(func(s *Server) interface{} { return &Namespace{s} })
}
