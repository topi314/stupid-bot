package bot

import (
	"reflect"
	"testing"

	"github.com/disgoorg/snowflake/v2"
)

func TestRecipients(t *testing.T) {
	me, other := snowflake.ID(1), snowflake.ID(2)
	b := &Bot{Config: Config{Notifications: NotificationsConfig{UserIDs: []snowflake.ID{me, other, me}}}}
	for _, tt := range []struct {
		name  string
		actor Actor
		want  []snowflake.ID
	}{
		{"what I do myself isn't news to me", UserActor(me), []snowflake.ID{other}},
		{"what a bot does for me is", Actor{UserID: me, Bot: true}, []snowflake.ID{me, other}},
		{"share link comments are", Actor{Share: true, ShareName: "Max"}, []snowflake.ID{me, other}},
		{"the website without a login is", UserActor(0), []snowflake.ID{me, other}},
	} {
		if got := b.recipients(tt.actor); !reflect.DeepEqual(got, tt.want) {
			t.Errorf("%s: got %v, want %v", tt.name, got, tt.want)
		}
	}
}
