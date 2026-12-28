// Package record defines the wire format and measurements for one lab run.
package record

const (
	Magic  = "PM01"
	Probes = 1000
	Marker = 501
)

type Scenario struct {
	Name   string `json:"scenario"`
	A      int    `json:"delay_a_ms"`
	B      int    `json:"delay_b_ms"`
	CloseA bool   `json:"close_a_at_marker"`
}

var Scenarios = []Scenario{
	{"equal", 1, 1, false},
	{"faster", 10, 1, false},
	{"slower", 1, 10, false},
	{"retire", 10, 1, true},
}

func Schedule(rounds int) []Scenario {
	var cases []Scenario
	for i := range rounds {
		for j := range Scenarios {
			cases = append(cases, Scenarios[(i+j)%len(Scenarios)])
		}
	}
	return cases
}

type Run struct {
	Ports        [2]int  `json:"receiver_ifindices"`
	CaptureDrops int     `json:"capture_drops"`
	Trials       []Trial `json:"trials"`
}

type Trial struct {
	ID int `json:"id"`
	Scenario
	Start int64 `json:"call_start_ns"`
	End   int64 `json:"call_end_ns"`
	Receiver
}

type Receiver struct {
	Received [2]int `json:"received"`
	Accepted int    `json:"accepted"`
	LateA    []int  `json:"a_after_marker,omitempty"`
	Rejected []int  `json:"rejected,omitempty"`
}
