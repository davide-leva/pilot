package pve

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"time"
)

func CheckPower(ctx context.Context, c Config, vmid int) error {
	path := fmt.Sprintf("/vms/%d", vmid)
	endpoint := "/access/permissions"
	if vmid != 0 {
		endpoint += "?path=" + path
	}
	raw, err := request(ctx, c, http.MethodGet, endpoint)
	if err != nil {
		return err
	}
	var result struct {
		Data map[string]map[string]json.RawMessage
	}
	if json.Unmarshal(raw, &result) == nil {
		for scope, privileges := range result.Data {
			if vmid == 0 {
				for _, priv := range []string{"VM.PowerMgmt", "VM.Backup", "VM.Snapshot", "VM.Snapshot.Rollback", "VM.Config.CPU", "VM.Config.Memory", "VM.Config.Options"} {
					if privileges[priv] != nil {
						return nil
					}
				}
			}
			if scope == path && privileges["VM.PowerMgmt"] != nil {
				return nil
			}
		}
	}
	if vmid == 0 {
		return errors.New("The PVE token lacks guest management permissions")
	}

	return errors.New("The PVE token lacks VM.PowerMgmt for this VM")
}

var nodeName = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9.-]*$`)

func Allowed(vm Resource, action string) bool {
	if !guest(vm) {
		return false
	}
	switch action {
	case "start", "rollback":
		return vm.Status == "stopped"
	case "snapshot", "delete-snapshot", "backup", "configure":
		return vm.Status == "running" || vm.Status == "stopped"
	case "shutdown", "reboot", "maintenance":
		return vm.Status == "running"
	}
	return false
}

// Never retry a POST. Only the task's exit status confirms completion.
func waitTask(ctx context.Context, c Config, vm Resource, body []byte) (string, string) {
	var task struct{ Data string }
	const uncertain = "Result unverified. Check Proxmox tasks before retrying"
	if json.Unmarshal(body, &task) != nil || !strings.HasPrefix(task.Data, "UPID:"+vm.Node+":") || strings.ContainsAny(task.Data, "/\\\r\n") {
		return "manual", uncertain
	}
	path := "/nodes/" + vm.Node + "/tasks/" + url.PathEscape(task.Data) + "/status"
	for {
		raw, err := request(ctx, c, http.MethodGet, path)
		var result struct {
			Data struct{ Status, ExitStatus string }
		}
		if err == nil && json.Unmarshal(raw, &result) == nil && result.Data.Status == "stopped" {
			switch result.Data.ExitStatus {
			case "OK":
				return "completed", "Operation completed by Proxmox"
			case "":
				return "manual", uncertain
			default:
				return "failed", "Operation failed. Check the Proxmox task log"
			}
		}
		select {
		case <-ctx.Done():
			return "manual", uncertain
		case <-time.After(2 * time.Second):
		}
	}
}
