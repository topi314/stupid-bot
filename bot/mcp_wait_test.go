package bot

import (
	"reflect"
	"testing"
	"time"

	"github.com/topi314/stupid-bot/internal/db/dbsqlc"
)

func TestCommentWaiters(t *testing.T) {
	var w commentWaiters
	one, two := w.wait(1), w.wait(2)
	w.commented(1)
	select {
	case <-one:
	case <-time.After(time.Second):
		t.Fatal("a comment on issue 1 didn't wake its waiters")
	}
	select {
	case <-two:
		t.Fatal("a comment on issue 1 woke the waiters of issue 2")
	default:
	}
	// Commenting again without anyone waiting must not close a closed channel.
	w.commented(1)
	w.commented(3)
}

func TestNewComments(t *testing.T) {
	comments := []dbsqlc.IssueComment{{ID: 1}, {ID: 2, ViaBot: true}, {ID: 3}, {ID: 4, ViaBot: true}, {ID: 5}}
	if got := newComments(comments, 2); !reflect.DeepEqual(got, []int64{3, 5}) {
		t.Fatalf("got %v, want the comments after 2 a bot didn't make", got)
	}
	if got := newComments(comments, 5); got != nil {
		t.Fatalf("got %v, want none", got)
	}
}
