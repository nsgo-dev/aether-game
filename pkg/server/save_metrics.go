package server

import (
	"fmt"
	"io"

	"github.com/nsgo-dev/aether-game/pkg/progression"
	"github.com/nsgo-dev/aether-game/pkg/sim"
)

// SocialQueueCollector returns a collector for gameserver.Health.AddCollector that exports the shared social registry writer (guilds, Auction House, friends, pending invites) as the aether_social_queue_pending and aether_social_queue_failing gauges and the aether_social_write_failures_total counter, in the Prometheus text format for the same reason as SaveQueueCollector.
func SocialQueueCollector(h *sim.SocialHub) func(io.Writer) {
	return func(w io.Writer) {
		if h == nil {
			return
		}
		st := h.Stats()
		failing := 0
		if st.Failing {
			failing = 1
		}
		fmt.Fprintf(w, "# HELP aether_social_queue_pending Social registry writes waiting to reach the store, including one being retried.\n")
		fmt.Fprintf(w, "# TYPE aether_social_queue_pending gauge\naether_social_queue_pending %d\n", st.Pending)
		fmt.Fprintf(w, "# HELP aether_social_queue_failing 1 while the oldest queued social registry write is failing and being retried.\n")
		fmt.Fprintf(w, "# TYPE aether_social_queue_failing gauge\naether_social_queue_failing %d\n", failing)
		fmt.Fprintf(w, "# HELP aether_social_write_failures_total Social registry write attempts that failed.\n")
		fmt.Fprintf(w, "# TYPE aether_social_write_failures_total counter\naether_social_write_failures_total %d\n", st.Failures)
	}
}

// SaveQueueCollector returns a collector for gameserver.Health.AddCollector that exports the character save queue as aether_save_queue_pending, aether_save_queue_inflight and aether_save_queue_failing gauges and the aether_save_writes_total and aether_save_write_failures_total counters. The framework has no generic gauge/counter registry yet (https://github.com/nsgo-dev/nsgo-game/issues/3901), so it writes the Prometheus text format directly, like the framework's own collectors.
func SaveQueueCollector(q *progression.SaveQueue) func(io.Writer) {
	return func(w io.Writer) {
		if q == nil {
			return
		}
		st := q.Stats()
		fmt.Fprintf(w, "# HELP aether_save_queue_pending Characters with a profile snapshot waiting to be written, including failed writes waiting for a retry.\n")
		fmt.Fprintf(w, "# TYPE aether_save_queue_pending gauge\naether_save_queue_pending %d\n", st.Pending)
		fmt.Fprintf(w, "# HELP aether_save_queue_inflight Profile writes currently running.\n")
		fmt.Fprintf(w, "# TYPE aether_save_queue_inflight gauge\naether_save_queue_inflight %d\n", st.InFlight)
		fmt.Fprintf(w, "# HELP aether_save_queue_failing Characters whose latest profile write failed and is waiting for a retry.\n")
		fmt.Fprintf(w, "# TYPE aether_save_queue_failing gauge\naether_save_queue_failing %d\n", st.Failing)
		fmt.Fprintf(w, "# HELP aether_save_writes_total Profile writes that succeeded.\n")
		fmt.Fprintf(w, "# TYPE aether_save_writes_total counter\naether_save_writes_total %d\n", st.Saved)
		fmt.Fprintf(w, "# HELP aether_save_write_failures_total Profile writes that failed.\n")
		fmt.Fprintf(w, "# TYPE aether_save_write_failures_total counter\naether_save_write_failures_total %d\n", st.Failures)
	}
}
