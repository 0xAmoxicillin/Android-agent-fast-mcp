package helper

import "testing"

func TestServiceList(t *testing.T) {
	if got := addService("null", Service); got != Service {
		t.Fatalf("addService(null) = %q", got)
	}
	if got := addService("cn.other/.Svc", Service); got != "cn.other/.Svc:"+Service {
		t.Fatalf("addService = %q", got)
	}
	if got := addService("cn.other/.Svc:"+Service, Service); got != "cn.other/.Svc:"+Service {
		t.Fatalf("duplicate addService = %q", got)
	}
	if got := removeService("cn.other/.Svc:"+Service, Service); got != "cn.other/.Svc" {
		t.Fatalf("removeService = %q", got)
	}
	if got := removeService(Service, Service); got != "" {
		t.Fatalf("removeService sole = %q", got)
	}
}
