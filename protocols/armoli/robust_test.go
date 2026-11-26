package armoli

import (
	"testing"

	"trackcore/protocols/internal/groupc/groupctest"
)

func TestRobust(t *testing.T) {
	a := New()
	for _, in := range []string{"", ";", "[;", "[W;", "[W1;", "[M;", "[Q;;",
		"[M869867039550712160821153237N41.033508E029.2697032F00036000000410006B00000000@A>0000ZZ;;",
		"[M869867039550712160821153237N41.033508E029.2697032F00036000000410006B00000000@A>00000C;;"} {
		groupctest.CheckRobustArrival(t, a, []byte(in))
	}
}
