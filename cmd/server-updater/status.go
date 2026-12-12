//go:build linux

package main

import (
	"strings"

	"google.golang.org/protobuf/proto"
	pb "p2pstream/gen/proto/p2pstream/v1"
)

const maxResponse = 64 << 10

func page[T any](items []T, requested uint32) ([]T, uint32, uint32) {
	const size = 10
	pages := uint32((len(items) + size - 1) / size)
	if pages == 0 {
		return nil, 0, 0
	}
	number := min(max(requested, 1), pages)
	start := int(number-1) * size
	return items[start:min(start+size, len(items))], number, pages
}

func diagnostic(text string) string {
	if len(text) <= 384 {
		return text
	}
	return strings.ToValidUTF8(text[:384], "") + "…"
}

// The controller owns the full snapshot. Bound the wire representation
// without forgetting skipped releases or losing outstanding cleanup work.
func response(v *pb.ServerUpdatesResponse, q *pb.ServerUpdatesRequest) *pb.ServerUpdatesResponse {
	if q.Action == "readiness" {
		return &pb.ServerUpdatesResponse{Busy: v.Busy, Current: v.Current, UpdaterVersion: v.UpdaterVersion, Revision: v.Revision, Policy: proto.CloneOf(v.Policy)}
	}
	out := proto.CloneOf(v)
	out.Failures, out.FailurePage, out.FailurePages = page(out.Failures, q.FailurePage)
	out.PendingCleanup, out.CleanupPage, out.CleanupPages = page(out.PendingCleanup, q.CleanupPage)
	out.LastError = diagnostic(out.LastError)
	out.Status = diagnostic(out.Status)
	out.UpdaterWarning = diagnostic(out.UpdaterWarning)
	for _, f := range out.Failures {
		f.Reason = diagnostic(f.Reason)
	}
	for _, e := range out.History {
		e.Detail = diagnostic(e.Detail)
	}
	return out
}
