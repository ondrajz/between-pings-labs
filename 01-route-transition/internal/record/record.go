// Package record describes the measurements shared by the live lab and replay.
package record

const (
	Magic  = "RTv1"
	Probes = 4000
)

type Run struct {
	Ports        []int   `json:"ports"` // Linux interface indices: ingress, A, B
	CaptureDrops int     `json:"capture_drops"`
	Trials       []Trial `json:"trials"`
}

type Trial struct {
	ID       int    `json:"trial"`
	Method   string `json:"method"`
	Sent     int    `json:"sent"`
	Calls    []Call `json:"calls"`
	Received []int  `json:"received"`
}

type Call struct {
	Op    string `json:"op"`
	Start int64  `json:"start_ns"`
	End   int64  `json:"end_ns"`
}

func Schedule(pairs int) []string {
	methods := []string{"steady-A", "steady-B", "pause"}
	for range pairs {
		methods = append(methods, "delete-add", "replace")
	}
	return methods
}
