package sysstat

import (
	"testing"
	"time"
)

func TestNetworkTotals(t *testing.T) {
	dev := `Inter-|   Receive                                                |  Transmit
 face |bytes    packets errs drop fifo frame compressed multicast|bytes    packets
    lo: 900 1 0 0 0 0 0 0 900 1 0 0 0 0 0 0
  eth0: 1000 5 0 0 0 0 0 0 2000 6 0 0 0 0 0 0
veth12: 500 5 0 0 0 0 0 0 500 6 0 0 0 0 0 0
`
	if d, u := parseNetDev(dev); d != 1000 || u != 2000 {
		t.Errorf("linux %d %d", d, u)
	}
	ns := `Name  Mtu   Network       Address            Ipkts Ierrs     Ibytes    Opkts Oerrs     Obytes  Coll
lo0   16384 <Link#1>                          10     0        900       10     0        900     0
en0   1500  <Link#14>   aa:bb:cc:dd:ee:ff     10     0       1000       10     0       2000     0
en0   1500  192.168.1     192.168.1.2         10     -       1000       10     -       2000     -
`
	if d, u := parseNetstat(ns); d != 1000 || u != 2000 {
		t.Errorf("mac %d %d", d, u)
	}
	var c netCounter
	now := time.Now()
	if d, _ := c.rates(100, 100, now); d != nil {
		t.Error("a rate from one reading")
	}
	d, u := c.rates(1100, 600, now.Add(5*time.Second))
	if d == nil || *d != 200 || *u != 100 {
		t.Error("rates", d, u)
	}
}
