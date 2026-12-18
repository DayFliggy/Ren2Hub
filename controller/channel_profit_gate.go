package controller

import (
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/service"
)

type channelRatioSaveResult struct {
	updated   bool
	blocked   bool
	forced    bool
	warnings  []service.ProfitMarginWarning
	profitErr error
	updateErr error
}

func saveChannelRatioWithProfitGate(channelID int, ratio string, force bool, save func() (bool, error)) channelRatioSaveResult {
	var result channelRatioSaveResult
	err := service.WithProfitMutationLock(func() error {
		settings, err := model.CurrentProfitControlSettings()
		if err != nil {
			result.profitErr = err
			return err
		}
		if settings.Config.Enabled {
			evaluation, err := service.EvaluateProfitDraft(service.ProfitEvaluateRequest{
				ChannelRatioOverride: &service.ProfitChannelRatioOverride{
					ChannelID: channelID, ChannelRatio: ratio,
				},
			})
			if err != nil {
				result.profitErr = err
				return err
			}
			if evaluation.Blocked {
				if !force {
					result.blocked = true
					result.warnings = evaluation.Warnings
					return nil
				}
				result.forced = true
			}
		}
		result.updated, result.updateErr = save()
		return result.updateErr
	})
	if result.updateErr == nil && result.profitErr == nil {
		result.updateErr = err
	}
	return result
}
