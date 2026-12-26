package model

import (
	"context"
	"time"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

// UID comparisons must be byte-exact even on case-insensitive databases.
func (row UpstreamAccountIdentity) resolve(accountID int, uid string) ResolvedChannelIdentity {
	id := defaultAccountIdentity(accountID)
	if row.AccountCredentialUID != uid {
		return id
	}
	return id.customized(row.AnimalKey, row.DisplayName, row.DisplayNameEn, row.UpdatedAt)
}

// The owner and the customization must be read in one snapshot, including
// when a concurrent account deletion removes both rows.
const upstreamIdentityColumns = `a.id AS upstream_account_id,
	u.account_credential_uid AS upstream_account_credential_uid,
	u.animal_key AS upstream_animal_key, u.display_name AS upstream_display_name,
	u.display_name_en AS upstream_display_name_en, u.updated_at AS upstream_updated_at`

type ManagedUpstreamAccount struct {
	UpstreamAccount
	Mapping UpstreamAccountIdentity `json:"-" gorm:"embedded;embeddedPrefix:upstream_"`
}

func (a ManagedUpstreamAccount) Identity() ResolvedChannelIdentity {
	return a.Mapping.resolve(a.ID, a.CredentialUID)
}

func managedUpstreamAccounts(ctx context.Context) *gorm.DB {
	db := upstreamDB().WithContext(ctx)
	table := db.NamingStrategy.TableName
	return db.Table(table("UpstreamAccount") + " AS a").
		Select(`a.id, a.name, a.platform, a.base_url, a.proxy_url, a.credential_uid,
			a.status, a.groups_json, a.subscriptions_json, a.site_meta_json, a.last_error,
			a.default_recharge_price_cny, a.last_sync_at, a.next_sync_at, ` + upstreamIdentityColumns).
		Joins("LEFT JOIN " + table("UpstreamAccountIdentity") + " AS u ON u.account_id = a.id")
}

func ListManagedUpstreamAccounts(ctx context.Context) ([]ManagedUpstreamAccount, error) {
	var rows []ManagedUpstreamAccount
	err := managedUpstreamAccounts(ctx).Order("a.id").Find(&rows).Error
	return rows, err
}

func GetManagedUpstreamAccount(ctx context.Context, id int) (*ManagedUpstreamAccount, error) {
	var row ManagedUpstreamAccount
	if err := managedUpstreamAccounts(ctx).Where("a.id = ?", id).Take(&row).Error; err != nil {
		return nil, err
	}
	return &row, nil
}

func UpsertUpstreamAccountIdentity(ctx context.Context, accountID int, key, zh, en string) (ResolvedChannelIdentity, error) {
	input, err := validateAnimalIdentity(key, zh, en)
	if err != nil {
		return ResolvedChannelIdentity{}, err
	}
	err = withLockedAccount(ctx, accountID, func(tx *gorm.DB, account *UpstreamAccount) error {
		input.UpdatedAt = time.Now().Unix()
		rec := UpstreamAccountIdentity{
			AccountID: account.ID, AccountCredentialUID: account.CredentialUID,
			AnimalKey: input.AnimalKey, DisplayName: input.DisplayName,
			DisplayNameEn: input.DisplayNameEn, UpdatedAt: input.UpdatedAt,
		}
		return tx.Clauses(clause.OnConflict{
			Columns:   []clause.Column{{Name: "account_id"}},
			DoUpdates: clause.AssignmentColumns([]string{"account_credential_uid", "animal_key", "display_name", "display_name_en", "updated_at"}),
		}).Create(&rec).Error
	})
	if err != nil {
		return ResolvedChannelIdentity{}, err
	}
	return defaultAccountIdentity(accountID).customized(input.AnimalKey, input.DisplayName, input.DisplayNameEn, input.UpdatedAt), nil
}

func DeleteUpstreamAccountIdentity(ctx context.Context, accountID int) (ResolvedChannelIdentity, error) {
	err := withLockedAccount(ctx, accountID, func(tx *gorm.DB, _ *UpstreamAccount) error {
		return tx.Where("account_id = ?", accountID).Delete(&UpstreamAccountIdentity{}).Error
	})
	if err != nil {
		return ResolvedChannelIdentity{}, err
	}
	return defaultAccountIdentity(accountID), nil
}

// Copy the most recently edited current channel per account, keeping the
// originals for unbinding. Commit the marker with the copies so a later
// reset cannot resurrect the legacy mappings on restart.
func migrateUpstreamAccountIdentities(db *gorm.DB) error {
	return db.Transaction(func(tx *gorm.DB) error {
		marker := Option{Key: "UpstreamAccountIdentitiesMigratedV1", Value: "true"}
		var count int64
		if err := tx.Model(&Option{}).Where(&Option{Key: marker.Key}).Count(&count).Error; err != nil || count != 0 {
			return err
		}
		table := tx.NamingStrategy.TableName
		var rows []struct {
			UpstreamAccountIdentity
			ExistingUID *string
		}
		err := tx.Table(table("ChannelIdentity") + " AS i").
			Select("a.id AS account_id, a.credential_uid AS account_credential_uid, u.account_credential_uid AS existing_uid, i.animal_key, i.display_name, i.display_name_en, i.updated_at").
			Joins("JOIN " + table("Channel") + " AS c ON c.id = i.channel_id AND COALESCE(c.created_time, 0) = i.channel_created_time").
			Joins("JOIN " + table("UpstreamChannelBinding") + " AS b ON b.channel_id = i.channel_id AND b.channel_created_time = i.channel_created_time").
			Joins("JOIN " + table("UpstreamAccount") + " AS a ON a.id = b.account_id").
			Joins("LEFT JOIN " + table("UpstreamAccountIdentity") + " AS u ON u.account_id = a.id").
			Order("a.id, i.updated_at DESC, i.channel_id").Scan(&rows).Error
		if err != nil {
			return err
		}
		var selected []UpstreamAccountIdentity
		for _, row := range rows {
			if len(selected) > 0 && selected[len(selected)-1].AccountID == row.AccountID {
				continue
			}
			input, err := validateAnimalIdentity(row.AnimalKey, row.DisplayName, row.DisplayNameEn)
			if err != nil {
				continue
			}
			if row.ExistingUID != nil {
				if *row.ExistingUID == row.AccountCredentialUID {
					continue
				}
				// Only replace a customization left by a previous owner of this ID.
				if err := tx.Where("account_id = ?", row.AccountID).Delete(&UpstreamAccountIdentity{}).Error; err != nil {
					return err
				}
			}
			row.AnimalKey, row.DisplayName, row.DisplayNameEn = input.AnimalKey, input.DisplayName, input.DisplayNameEn
			selected = append(selected, row.UpstreamAccountIdentity)
		}
		if len(selected) > 0 {
			if err := tx.Clauses(clause.OnConflict{DoNothing: true}).CreateInBatches(&selected, 100).Error; err != nil {
				return err
			}
		}
		return tx.Create(&marker).Error
	})
}
