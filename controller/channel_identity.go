package controller

import (
	"errors"
	"net/http"
	"strconv"
	"strings"

	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/service"
	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
)

func writeChannelIdentityError(c *gin.Context, err error) {
	if errors.Is(err, gorm.ErrRecordNotFound) {
		upstreamFailure(c, http.StatusNotFound, "not_found")
		return
	}
	if errors.Is(err, model.ErrInvalidAnimalKey) {
		upstreamFailure(c, http.StatusBadRequest, "invalid_animal_key")
		return
	}
	if errors.Is(err, model.ErrInvalidChannelIdentityName) {
		upstreamFailure(c, http.StatusBadRequest, "invalid_channel_identity_name")
		return
	}
	upstreamFailure(c, http.StatusInternalServerError, "channel_identity_operation_failed")
}

func ListChannelIdentities(c *gin.Context) {
	var filterIDs []int
	if raw := strings.TrimSpace(c.Query("channel_ids")); raw != "" {
		parts := strings.Split(raw, ",")
		if len(parts) > 500 {
			upstreamFailure(c, http.StatusBadRequest, "invalid_id")
			return
		}
		filterIDs = make([]int, 0, len(parts))
		for _, part := range parts {
			id, err := strconv.Atoi(strings.TrimSpace(part))
			if err != nil || id <= 0 {
				upstreamFailure(c, http.StatusBadRequest, "invalid_id")
				return
			}
			filterIDs = append(filterIDs, id)
		}
	}
	result, err := service.ListAdminChannelIdentities(c.Request.Context(), filterIDs)
	if err != nil {
		writeChannelIdentityError(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"success": true, "data": result})
}

func UpdateChannelIdentity(c *gin.Context) {
	channelID, err := strconv.Atoi(c.Param("channel_id"))
	if err != nil || channelID <= 0 {
		upstreamFailure(c, http.StatusBadRequest, "invalid_id")
		return
	}
	var body struct {
		AnimalKey     string `json:"animal_key"`
		DisplayName   string `json:"display_name"`
		DisplayNameEn string `json:"display_name_en"`
	}
	if !upstreamBody(c, &body) {
		return
	}
	resolved, err := service.UpdateChannelIdentity(c.Request.Context(), channelID, body.AnimalKey, body.DisplayName, body.DisplayNameEn)
	if err != nil {
		writeChannelIdentityError(c, err)
		return
	}
	recordManageAudit(c, "channel.identity.update", map[string]any{
		"channel_id":      channelID,
		"animal_key":      resolved.AnimalKey,
		"display_name":    resolved.DisplayName,
		"display_name_en": resolved.DisplayNameEn,
	})
	c.JSON(http.StatusOK, gin.H{"success": true, "data": resolved})
}

func ResetChannelIdentity(c *gin.Context) {
	channelID, err := strconv.Atoi(c.Param("channel_id"))
	if err != nil || channelID <= 0 {
		upstreamFailure(c, http.StatusBadRequest, "invalid_id")
		return
	}
	resolved, err := service.ResetChannelIdentity(c.Request.Context(), channelID)
	if err != nil {
		writeChannelIdentityError(c, err)
		return
	}
	recordManageAudit(c, "channel.identity.reset", map[string]any{
		"channel_id": channelID,
	})
	c.JSON(http.StatusOK, gin.H{"success": true, "data": resolved})
}
