package model

import (
	"bytes"
	"log"
	"strings"
	"testing"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/constant"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
	glog "gorm.io/gorm/logger"
)

func TestRestoredNativeControlCredentialSQL(t *testing.T) {
	useScheduledChannelDatabase(t)
	ch := Channel{Type: constant.ChannelTypeTaskPlugin, Status: common.ChannelStatusEnabled, Key: "fixture-old-credential"}
	require.NoError(t, DB.Create(&ch).Error)
	var out bytes.Buffer
	DB = DB.Session(&gorm.Session{Logger: glog.New(log.New(&out, "", 0), glog.Config{LogLevel: glog.Info})})
	var saved Channel
	require.NoError(t, DB.First(&saved, ch.Id).Error)
	require.NotZero(t, out.Len(), "the test logger must be active")
	out.Reset()
	_, err := UpdateChannelLocked(ch.Id, func(c *Channel) error {
		c.Key = "fixture-new-credential"
		return nil
	})
	require.NoError(t, err)
	require.NoError(t, UpdateTaskPluginChannelLocked(ch.Id, func(c *Channel, _ []*Channel) error {
		c.Key = "fixture-login-credential"
		return nil
	}))
	require.NoError(t, DB.First(&saved, ch.Id).Error)
	require.True(t, saved.Key == "fixture-login-credential")
	for _, value := range []string{ch.Key, "fixture-new-credential", saved.Key} {
		if strings.Contains(out.String(), value) {
			t.Error("CONTROL_CREDENTIAL_SQL: credential included in SQL diagnostics")
		}
	}
}
