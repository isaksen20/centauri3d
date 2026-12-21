package main

import (
	"context"
	"log"
	"net"
	"os/exec"
	"time"

	"centauri3d/internal/lanpair"
)

const localAdminName = "centauri3d.local"

func preferredLANAddress(bound net.IP) net.IP {
	if lanpair.Private(bound) {
		return bound
	}
	// A UDP route lookup chooses the primary interface without sending a packet.
	if conn, err := net.Dial("udp4", "192.0.2.1:9"); err == nil {
		ip := conn.LocalAddr().(*net.UDPAddr).IP
		conn.Close()
		if lanpair.Private(ip) {
			return ip
		}
	}
	nets := lanpair.Interfaces()
	if len(nets) > 0 {
		return nets[0].IP
	}
	return nil
}

func advertiseAdmin(ctx context.Context, bound net.IP) {
	publisher, err := exec.LookPath("avahi-publish-address")
	if err != nil {
		log.Print("Avahi mangler. Bruk serverens IP for administrasjon.")
		return
	}
	ticker := time.NewTicker(15 * time.Second)
	defer ticker.Stop()
	for ctx.Err() == nil {
		if address := preferredLANAddress(bound); address != nil {
			child, cancel := context.WithCancel(ctx)
			cmd := exec.CommandContext(child, publisher, "--no-reverse", localAdminName, address.String())
			if err = cmd.Start(); err == nil {
				done := make(chan error, 1)
				go func() { done <- cmd.Wait() }()
			loop:
				for {
					select {
					case <-ctx.Done():
						cancel()
						<-done
						return
					case err = <-done:
						if err != nil {
							log.Print("Avahi kunne ikke publisere " + localAdminName + ". Bruk serverens IP ved behov.")
						}
						break loop
					case <-ticker.C:
						if next := preferredLANAddress(bound); !address.Equal(next) {
							cancel()
							<-done
							break loop
						}
					}
				}
			}
			cancel()
		}
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}
