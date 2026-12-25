package vnvrmobile

// The installer tools (site store, handover packages): one JSON bridge to
// core/internal/installer (docs/reference/handover.md).

import (
	"context"

	"github.com/vnvr-app/vnvr-desktop/core/internal/installer"
)

var installerService = &installer.Service{}

// Installer runs one installer method; params and result are JSON. Methods:
// store.open, store.restorePrevious, store.setAside, store.snapshot, store.importLegacy, customer.save,
// customer.delete, project.save, project.delete, project.setActive,
// device.save, device.delete, device.assign, handover.receiveCode,
// handover.readCode, handover.build, handover.delivered, handover.open,
// handover.send, store.backup, store.inspectBackup, store.restore, price.save,
// price.delete, doc.save, doc.list, doc.delete, net.ping, net.ports,
// net.trace, model.save, model.delete. Nothing
// is logged.
func Installer(method, paramsJSON string) (string, error) {
	switch method {
	case installer.MethodSend:
		return installer.SendPackage(context.Background(), paramsJSON)
	case methodPing, methodPorts:
		return netTool(method, paramsJSON)
	case methodTrace:
		return traceRoute(paramsJSON)
	}
	return installerService.Call(method, paramsJSON)
}
