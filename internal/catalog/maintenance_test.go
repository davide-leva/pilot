package catalog

import (
	"strings"
	"testing"
)

func TestMaintenancePage(t *testing.T) {
	if strings.Contains(maintenanceJS, "<style") || !strings.Contains(maintenanceJS, "/.pilot/maintenance.css") || !strings.Contains(onlineConfig, maintenanceCSS) || !strings.Contains(maintenanceConfig(10), maintenanceCSS) || !strings.Contains(pageConfig, `maintenance\.css`) {
		t.Fatal("stylesheet must be available before and during maintenance")
	}
	for _, seconds := range []int{0, 10, 120} {
		config := maintenanceConfig(seconds)
		if !pilotPage(config) || pilotPage(config+"\n# custom") || pilotPage(onlineConfig) {
			t.Fatal("only exact Pilot pages can be restored")
		}
	}
	for _, body := range []string{maintenanceHTML, maintenanceJS, maintenanceCSS} {
		if len(body) >= 3850 || strings.ContainsAny(body, "'$\\") {
			t.Fatal("unsafe or oversized nginx directive", len(body))
		}
	}
	if !strings.Contains(pageConfig, `data-maintenance="$request_method"`) || strings.Contains(MaintenanceHTML(), "<script") {
		t.Fatal("invalid preview")
	}
}
