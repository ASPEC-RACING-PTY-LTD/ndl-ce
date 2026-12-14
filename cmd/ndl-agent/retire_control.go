package main

import (
	"context"
	"log"
	"time"

	"github.com/no-dal/ndl-ce/internal/hostos/debian"
)

// retireControl turns off an unclaimed control plane on a joined worker.
// Workers installed with the nodal metapackage run one, serving its setup
// page to anyone who reaches port 8080. It checks shortly after start (once
// the control plane has had time to come up) and then hourly, so a package
// upgrade that turns it back on is caught too. Undo on a node that should
// run a control plane: systemctl unmask ndl-control.service, then enable it.
func retireControl() {
	time.Sleep(90 * time.Second)
	for {
		retired, err := debian.RetireUnclaimedControl(context.Background())
		switch {
		case err != nil:
			log.Printf("worker: turning off the unclaimed control plane: %v", err)
		case retired:
			log.Printf("worker: turned off the unclaimed control plane (ndl-control masked); this node is driven by its cluster's control node")
		}
		time.Sleep(time.Hour)
	}
}
