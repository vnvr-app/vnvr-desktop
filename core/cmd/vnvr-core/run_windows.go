//go:build windows

package main

import (
	"context"
	"log/slog"
	"os"
	"os/signal"

	"golang.org/x/sys/windows/svc"
)

// serviceName is the service `vnvr-core service install` registers
// (service_windows.go, run by the installer). It runs as the virtual account
// NT SERVICE\vnvr-core with --data-dir (the
// installing user's %LOCALAPPDATA%\VNVR, with write access granted to the
// service account), --media-dir and --allow-sid <installing user>.
const serviceName = "vnvr-core"

func runPlatform(c config) error {
	isSvc, err := svc.IsWindowsService()
	if err != nil {
		return err
	}
	if !isSvc {
		log, closer, err := newLogger(c)
		if err != nil {
			return err
		}
		defer closer.Close()
		ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
		defer stop()
		return run(ctx, c, log)
	}
	c.LogFile = true // a service has no console
	c.Service = true
	log, closer, err := newLogger(c)
	if err != nil {
		return err
	}
	defer closer.Close()
	return svc.Run(serviceName, &service{c: c, log: log})
}

type service struct {
	c   config
	log *slog.Logger
}

// Execute implements svc.Handler.
func (s *service) Execute(_ []string, req <-chan svc.ChangeRequest, status chan<- svc.Status) (bool, uint32) {
	status <- svc.Status{State: svc.StartPending}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	ready := make(chan struct{})
	s.c.ready = func() { close(ready) }
	done := make(chan error, 1)
	go func() { done <- run(ctx, s.c, s.log) }()

	select {
	case <-ready:
	case err := <-done:
		s.log.Error("vnvr-core failed to start", "err", err)
		return true, 1
	}
	const accepts = svc.AcceptStop | svc.AcceptShutdown
	status <- svc.Status{State: svc.Running, Accepts: accepts}
	for {
		select {
		case r := <-req:
			switch r.Cmd {
			case svc.Interrogate:
				status <- r.CurrentStatus
			case svc.Stop, svc.Shutdown:
				status <- svc.Status{State: svc.StopPending}
				cancel()
				if err := <-done; err != nil {
					s.log.Error("vnvr-core stopped with an error", "err", err)
				}
				// Asked to stop: a failure here would start it again.
				return false, 0
			}
		case err := <-done:
			// Exited on its own: report failure so the service recovery restarts us.
			if err != nil {
				s.log.Error("vnvr-core exited", "err", err)
			}
			return true, 1
		}
	}
}
