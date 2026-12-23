package familynotify

import (
	"context"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestClip(t *testing.T) {
	require.Equal(t, "abc", clip("abc", 3))
	require.Equal(t, "ab…", clip("abcd", 3))
	require.Equal(t, "नम…", clip("नमस्ते", 3), "counts characters, not bytes")
}

func TestNilNotifierSendsNothing(t *testing.T) {
	var n *Notifier
	got, err := n.Parents(context.Background(), "s", []ChildNotice{{StudentID: "x"}})
	require.NoError(t, err)
	require.Zero(t, got)
	got, err = n.Audience(context.Background(), "s", nil, nil, Notice{})
	require.NoError(t, err)
	require.Zero(t, got)
}
