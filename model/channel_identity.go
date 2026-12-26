package model

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/QuantumNous/new-api/common"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
	"gorm.io/gorm/logger"
)

// AnimalSpecies defines one built-in animal identity (with day/night portrait
// artwork at /animals/{light,dark}/<key>.webp) for masking internal channel
// names on user-facing surfaces.
type AnimalSpecies struct {
	Key        string `json:"key"`
	NameZh     string `json:"name_zh"`
	NameEn     string `json:"name_en"`
	Category   string `json:"category"`
	NationalZh string `json:"national_zh,omitempty"`
	NationalEn string `json:"national_en,omitempty"`
	Tone       string `json:"tone"`
}

// ChannelIdentity persists an administrator-customized animal mapping for a
// channel. ChannelCreatedTime ties the mapping to a specific channel generation
// so recreated channels reusing the same ID do not inherit stale mappings.
type ChannelIdentity struct {
	ChannelID          int    `json:"channel_id" gorm:"primaryKey;autoIncrement:false"`
	ChannelCreatedTime int64  `json:"-" gorm:"not null;default:0"`
	AnimalKey          string `json:"animal_key" gorm:"size:48;not null"`
	DisplayName        string `json:"display_name" gorm:"size:128;not null;default:''"`
	DisplayNameEn      string `json:"display_name_en" gorm:"size:128;not null;default:''"`
	UpdatedAt          int64  `json:"updated_at" gorm:"not null;default:0"`
}

// UpstreamAccountIdentity persists an administrator-customized animal mapping
// for an upstream account.
type UpstreamAccountIdentity struct {
	AccountID            int    `json:"account_id" gorm:"primaryKey;autoIncrement:false"`
	AccountCredentialUID string `json:"-" gorm:"size:36;not null;default:''"`
	AnimalKey            string `json:"animal_key" gorm:"size:48;not null"`
	DisplayName          string `json:"display_name" gorm:"size:128;not null;default:''"`
	DisplayNameEn        string `json:"display_name_en" gorm:"size:128;not null;default:''"`
	UpdatedAt            int64  `json:"updated_at" gorm:"not null;default:0;autoUpdateTime:false"`
}

// ResolvedChannelIdentity is the effective animal identity for a channel after
// merging any persisted customization with deterministic default assignment.
type ResolvedChannelIdentity struct {
	ChannelID           int    `json:"channel_id,omitempty"`
	AccountID           int    `json:"account_id,omitempty"`
	AnimalKey           string `json:"animal_key"`
	DisplayName         string `json:"display_name"`
	DisplayNameEn       string `json:"display_name_en"`
	CustomDisplayName   string `json:"custom_display_name"`
	CustomDisplayNameEn string `json:"custom_display_name_en"`
	Customized          bool   `json:"customized"`
	Source              string `json:"source"` // "upstream", "channel", or "default"
	UpdatedAt           int64  `json:"updated_at"`
}

var (
	ErrChannelIdentityManaged     = errors.New("channel_identity_managed_by_upstream")
	ErrInvalidAnimalKey           = errors.New("invalid_animal_key")
	ErrInvalidChannelIdentityName = errors.New("invalid_channel_identity_name")
)

const maxChannelIdentityNameRunes = 48

const (
	IdentitySourceUpstream = "upstream"
	IdentitySourceChannel  = "channel"
	IdentitySourceDefault  = "default"
)

// builtInAnimalSpecies holds 135 species: 90 common + 45 uncommon (2:1 ratio),
// including national treasure animals across the globe.
var builtInAnimalSpecies = []AnimalSpecies{
	{Key: "red_fox", NameZh: "赤狐", NameEn: "Red Fox", Category: "common", NationalZh: "", NationalEn: "", Tone: "amber"},
	{Key: "snow_leopard", NameZh: "雪豹", NameEn: "Snow Leopard", Category: "uncommon", NationalZh: "阿富汗 / 吉尔吉斯斯坦", NationalEn: "Afghanistan / Kyrgyzstan", Tone: "slate"},
	{Key: "peregrine", NameZh: "游隼", NameEn: "Peregrine Falcon", Category: "common", NationalZh: "阿联酋", NationalEn: "UAE", Tone: "cobalt"},
	{Key: "beluga", NameZh: "白鲸", NameEn: "Beluga Whale", Category: "uncommon", NationalZh: "", NationalEn: "", Tone: "glacier"},
	{Key: "red_panda", NameZh: "小熊猫", NameEn: "Red Panda", Category: "uncommon", NationalZh: "尼泊尔", NationalEn: "Nepal", Tone: "terracotta"},
	{Key: "sea_otter", NameZh: "海獭", NameEn: "Sea Otter", Category: "common", NationalZh: "", NationalEn: "", Tone: "sage"},
	{Key: "lynx", NameZh: "欧亚猞猁", NameEn: "Eurasian Lynx", Category: "uncommon", NationalZh: "罗马尼亚 / 北马其顿", NationalEn: "Romania / North Macedonia", Tone: "ochre"},
	{Key: "crane", NameZh: "丹顶鹤", NameEn: "Red-crowned Crane", Category: "uncommon", NationalZh: "中国 / 日本", NationalEn: "China / Japan", Tone: "crimson"},
	{Key: "arctic_wolf", NameZh: "北极狼", NameEn: "Arctic Wolf", Category: "common", NationalZh: "", NationalEn: "", Tone: "steel"},
	{Key: "owl", NameZh: "雪鸮", NameEn: "Snowy Owl", Category: "common", NationalZh: "加拿大魁北克", NationalEn: "Quebec, Canada", Tone: "indigo"},
	{Key: "orca", NameZh: "虎鲸", NameEn: "Orca", Category: "common", NationalZh: "", NationalEn: "", Tone: "ocean"},
	{Key: "fennec", NameZh: "耳廓狐", NameEn: "Fennec Fox", Category: "uncommon", NationalZh: "阿尔及利亚", NationalEn: "Algeria", Tone: "sand"},
	{Key: "kingfisher", NameZh: "翠鸟", NameEn: "Kingfisher", Category: "common", NationalZh: "", NationalEn: "", Tone: "teal"},
	{Key: "capybara", NameZh: "水豚", NameEn: "Capybara", Category: "common", NationalZh: "", NationalEn: "", Tone: "moss"},
	{Key: "narwhal", NameZh: "独角鲸", NameEn: "Narwhal", Category: "uncommon", NationalZh: "", NationalEn: "", Tone: "cobalt"},
	{Key: "cheetah", NameZh: "猎豹", NameEn: "Cheetah", Category: "common", NationalZh: "", NationalEn: "", Tone: "amber"},
	{Key: "penguin", NameZh: "帝企鹅", NameEn: "Emperor Penguin", Category: "common", NationalZh: "", NationalEn: "", Tone: "slate"},
	{Key: "dolphin", NameZh: "海豚", NameEn: "Bottlenose Dolphin", Category: "common", NationalZh: "", NationalEn: "", Tone: "glacier"},
	{Key: "deer", NameZh: "梅花鹿", NameEn: "Sika Deer", Category: "common", NationalZh: "", NationalEn: "", Tone: "ochre"},
	{Key: "manta", NameZh: "蝠鲼", NameEn: "Giant Manta Ray", Category: "uncommon", NationalZh: "", NationalEn: "", Tone: "ocean"},
	{Key: "koala", NameZh: "考拉", NameEn: "Koala", Category: "common", NationalZh: "澳大利亚", NationalEn: "Australia", Tone: "sage"},
	{Key: "ibex", NameZh: "羱羊", NameEn: "Alpine Ibex", Category: "uncommon", NationalZh: "", NationalEn: "", Tone: "sand"},
	{Key: "swan", NameZh: "黑天鹅", NameEn: "Black Swan", Category: "common", NationalZh: "西澳大利亚", NationalEn: "Western Australia", Tone: "indigo"},
	{Key: "hedgehog", NameZh: "刺猬", NameEn: "Hedgehog", Category: "common", NationalZh: "", NationalEn: "", Tone: "terracotta"},
	{Key: "giant_panda", NameZh: "大熊猫", NameEn: "Giant Panda", Category: "common", NationalZh: "中国", NationalEn: "China", Tone: "slate"},
	{Key: "african_lion", NameZh: "非洲狮", NameEn: "African Lion", Category: "common", NationalZh: "英国 / 肯尼亚", NationalEn: "UK / Kenya", Tone: "amber"},
	{Key: "bengal_tiger", NameZh: "孟加拉虎", NameEn: "Bengal Tiger", Category: "common", NationalZh: "印度 / 孟加拉国", NationalEn: "India / Bangladesh", Tone: "terracotta"},
	{Key: "bald_eagle", NameZh: "白头海雕", NameEn: "Bald Eagle", Category: "common", NationalZh: "美国", NationalEn: "United States", Tone: "cobalt"},
	{Key: "brown_bear", NameZh: "棕熊", NameEn: "Brown Bear", Category: "common", NationalZh: "俄罗斯 / 芬兰", NationalEn: "Russia / Finland", Tone: "ochre"},
	{Key: "polar_bear", NameZh: "北极熊", NameEn: "Polar Bear", Category: "common", NationalZh: "格陵兰", NationalEn: "Greenland", Tone: "glacier"},
	{Key: "gray_wolf", NameZh: "灰狼", NameEn: "Gray Wolf", Category: "common", NationalZh: "意大利 / 土耳其", NationalEn: "Italy / Turkey", Tone: "steel"},
	{Key: "red_kangaroo", NameZh: "红袋鼠", NameEn: "Red Kangaroo", Category: "common", NationalZh: "澳大利亚", NationalEn: "Australia", Tone: "terracotta"},
	{Key: "asian_elephant", NameZh: "亚洲象", NameEn: "Asian Elephant", Category: "common", NationalZh: "泰国 / 老挝", NationalEn: "Thailand / Laos", Tone: "slate"},
	{Key: "african_elephant", NameZh: "非洲象", NameEn: "African Elephant", Category: "common", NationalZh: "博茨瓦纳", NationalEn: "Botswana", Tone: "sand"},
	{Key: "giraffe", NameZh: "长颈鹿", NameEn: "Giraffe", Category: "common", NationalZh: "坦桑尼亚", NationalEn: "Tanzania", Tone: "amber"},
	{Key: "plains_zebra", NameZh: "斑马", NameEn: "Plains Zebra", Category: "common", NationalZh: "博茨瓦纳", NationalEn: "Botswana", Tone: "steel"},
	{Key: "hippopotamus", NameZh: "河马", NameEn: "Hippopotamus", Category: "common", NationalZh: "", NationalEn: "", Tone: "slate"},
	{Key: "jaguar", NameZh: "美洲豹", NameEn: "Jaguar", Category: "common", NationalZh: "巴西", NationalEn: "Brazil", Tone: "amber"},
	{Key: "leopard", NameZh: "花豹", NameEn: "Leopard", Category: "common", NationalZh: "", NationalEn: "", Tone: "ochre"},
	{Key: "cougar", NameZh: "美洲狮", NameEn: "Cougar", Category: "common", NationalZh: "", NationalEn: "", Tone: "sand"},
	{Key: "north_american_beaver", NameZh: "北美河狸", NameEn: "Beaver", Category: "common", NationalZh: "加拿大", NationalEn: "Canada", Tone: "ochre"},
	{Key: "moose", NameZh: "驼鹿", NameEn: "Moose", Category: "common", NationalZh: "瑞典 / 挪威", NationalEn: "Sweden / Norway", Tone: "moss"},
	{Key: "reindeer", NameZh: "驯鹿", NameEn: "Reindeer", Category: "common", NationalZh: "", NationalEn: "", Tone: "steel"},
	{Key: "american_bison", NameZh: "美洲野牛", NameEn: "American Bison", Category: "common", NationalZh: "美国", NationalEn: "United States", Tone: "terracotta"},
	{Key: "horse", NameZh: "骏马", NameEn: "Wild Horse", Category: "common", NationalZh: "", NationalEn: "", Tone: "ochre"},
	{Key: "golden_eagle", NameZh: "金雕", NameEn: "Golden Eagle", Category: "common", NationalZh: "德国 / 墨西哥", NationalEn: "Germany / Mexico", Tone: "amber"},
	{Key: "peacock", NameZh: "蓝孔雀", NameEn: "Indian Peafowl", Category: "common", NationalZh: "印度", NationalEn: "India", Tone: "teal"},
	{Key: "gallic_rooster", NameZh: "高卢雄鸡", NameEn: "Gallic Rooster", Category: "common", NationalZh: "法国", NationalEn: "France", Tone: "crimson"},
	{Key: "european_robin", NameZh: "欧亚鸲", NameEn: "European Robin", Category: "common", NationalZh: "英国", NationalEn: "United Kingdom", Tone: "terracotta"},
	{Key: "whooper_swan", NameZh: "大天鹅", NameEn: "Whooper Swan", Category: "common", NationalZh: "芬兰", NationalEn: "Finland", Tone: "glacier"},
	{Key: "flamingo", NameZh: "火烈鸟", NameEn: "Flamingo", Category: "common", NationalZh: "巴哈马", NationalEn: "Bahamas", Tone: "crimson"},
	{Key: "barn_owl", NameZh: "仓鸮", NameEn: "Barn Owl", Category: "common", NationalZh: "", NationalEn: "", Tone: "sand"},
	{Key: "raven", NameZh: "渡鸦", NameEn: "Common Raven", Category: "common", NationalZh: "", NationalEn: "", Tone: "indigo"},
	{Key: "toucan", NameZh: "巨嘴鸟", NameEn: "Toco Toucan", Category: "common", NationalZh: "伯利兹", NationalEn: "Belize", Tone: "amber"},
	{Key: "scarlet_macaw", NameZh: "金刚鹦鹉", NameEn: "Scarlet Macaw", Category: "common", NationalZh: "洪都拉斯", NationalEn: "Honduras", Tone: "crimson"},
	{Key: "hummingbird", NameZh: "蜂鸟", NameEn: "Hummingbird", Category: "common", NationalZh: "牙买加", NationalEn: "Jamaica", Tone: "teal"},
	{Key: "pelican", NameZh: "鹈鹕", NameEn: "White Pelican", Category: "common", NationalZh: "", NationalEn: "", Tone: "glacier"},
	{Key: "albatross", NameZh: "信天翁", NameEn: "Albatross", Category: "common", NationalZh: "", NationalEn: "", Tone: "cobalt"},
	{Key: "mallard_duck", NameZh: "绿头鸭", NameEn: "Mallard Duck", Category: "common", NationalZh: "", NationalEn: "", Tone: "sage"},
	{Key: "white_stork", NameZh: "白鹳", NameEn: "White Stork", Category: "common", NationalZh: "立陶宛", NationalEn: "Lithuania", Tone: "crimson"},
	{Key: "barn_swallow", NameZh: "家燕", NameEn: "Barn Swallow", Category: "common", NationalZh: "爱沙尼亚", NationalEn: "Estonia", Tone: "cobalt"},
	{Key: "humpback_whale", NameZh: "座头鲸", NameEn: "Humpback Whale", Category: "common", NationalZh: "", NationalEn: "", Tone: "ocean"},
	{Key: "blue_whale", NameZh: "蓝鲸", NameEn: "Blue Whale", Category: "common", NationalZh: "", NationalEn: "", Tone: "cobalt"},
	{Key: "harbor_seal", NameZh: "斑海豹", NameEn: "Harbor Seal", Category: "common", NationalZh: "", NationalEn: "", Tone: "glacier"},
	{Key: "california_sea_lion", NameZh: "海狮", NameEn: "Sea Lion", Category: "common", NationalZh: "", NationalEn: "", Tone: "steel"},
	{Key: "walrus", NameZh: "海象", NameEn: "Walrus", Category: "common", NationalZh: "", NationalEn: "", Tone: "sand"},
	{Key: "green_sea_turtle", NameZh: "绿海龟", NameEn: "Green Sea Turtle", Category: "common", NationalZh: "", NationalEn: "", Tone: "teal"},
	{Key: "great_white_shark", NameZh: "大白鲨", NameEn: "Great White Shark", Category: "common", NationalZh: "", NationalEn: "", Tone: "steel"},
	{Key: "octopus", NameZh: "章鱼", NameEn: "Common Octopus", Category: "common", NationalZh: "", NationalEn: "", Tone: "indigo"},
	{Key: "clownfish", NameZh: "小丑鱼", NameEn: "Clownfish", Category: "common", NationalZh: "", NationalEn: "", Tone: "amber"},
	{Key: "koi_carp", NameZh: "锦鲤", NameEn: "Koi Carp", Category: "common", NationalZh: "日本", NationalEn: "Japan", Tone: "crimson"},
	{Key: "red_squirrel", NameZh: "红松鼠", NameEn: "Red Squirrel", Category: "common", NationalZh: "", NationalEn: "", Tone: "terracotta"},
	{Key: "raccoon", NameZh: "浣熊", NameEn: "Raccoon", Category: "common", NationalZh: "", NationalEn: "", Tone: "slate"},
	{Key: "european_badger", NameZh: "狗獾", NameEn: "European Badger", Category: "common", NationalZh: "", NationalEn: "", Tone: "steel"},
	{Key: "arctic_hare", NameZh: "雪兔", NameEn: "Arctic Hare", Category: "common", NationalZh: "", NationalEn: "", Tone: "glacier"},
	{Key: "chimpanzee", NameZh: "黑猩猩", NameEn: "Chimpanzee", Category: "common", NationalZh: "", NationalEn: "", Tone: "ochre"},
	{Key: "western_gorilla", NameZh: "大猩猩", NameEn: "Gorilla", Category: "common", NationalZh: "", NationalEn: "", Tone: "slate"},
	{Key: "orangutan", NameZh: "红毛猩猩", NameEn: "Orangutan", Category: "common", NationalZh: "", NationalEn: "", Tone: "terracotta"},
	{Key: "meerkat", NameZh: "狐獴", NameEn: "Meerkat", Category: "common", NationalZh: "", NationalEn: "", Tone: "sand"},
	{Key: "springbok", NameZh: "跳羚", NameEn: "Springbok", Category: "common", NationalZh: "南非", NationalEn: "South Africa", Tone: "ochre"},
	{Key: "camel", NameZh: "双峰骆驼", NameEn: "Bactrian Camel", Category: "common", NationalZh: "", NationalEn: "", Tone: "sand"},
	{Key: "alpaca", NameZh: "羊驼", NameEn: "Alpaca", Category: "common", NationalZh: "", NationalEn: "", Tone: "sand"},
	{Key: "sloth", NameZh: "树懒", NameEn: "Three-toed Sloth", Category: "common", NationalZh: "哥斯达黎加", NationalEn: "Costa Rica", Tone: "moss"},
	{Key: "giant_anteater", NameZh: "大食蚁兽", NameEn: "Giant Anteater", Category: "common", NationalZh: "", NationalEn: "", Tone: "slate"},
	{Key: "armadillo", NameZh: "犰狳", NameEn: "Armadillo", Category: "common", NationalZh: "", NationalEn: "", Tone: "ochre"},
	{Key: "porcupine", NameZh: "豪猪", NameEn: "Porcupine", Category: "common", NationalZh: "", NationalEn: "", Tone: "steel"},
	{Key: "wild_boar", NameZh: "野猪", NameEn: "Wild Boar", Category: "common", NationalZh: "", NationalEn: "", Tone: "ochre"},
	{Key: "yak", NameZh: "牦牛", NameEn: "Yak", Category: "common", NationalZh: "", NationalEn: "", Tone: "steel"},
	{Key: "shiba_inu", NameZh: "柴犬", NameEn: "Shiba Inu", Category: "common", NationalZh: "", NationalEn: "", Tone: "amber"},
	{Key: "husky", NameZh: "哈士奇", NameEn: "Siberian Husky", Category: "common", NationalZh: "", NationalEn: "", Tone: "glacier"},
	{Key: "british_shorthair", NameZh: "蓝猫", NameEn: "Shorthair Cat", Category: "common", NationalZh: "", NationalEn: "", Tone: "slate"},
	{Key: "chameleon", NameZh: "变色龙", NameEn: "Veiled Chameleon", Category: "common", NationalZh: "", NationalEn: "", Tone: "sage"},
	{Key: "green_iguana", NameZh: "绿鬣蜥", NameEn: "Green Iguana", Category: "common", NationalZh: "", NationalEn: "", Tone: "moss"},
	{Key: "nile_crocodile", NameZh: "尼罗鳄", NameEn: "Nile Crocodile", Category: "common", NationalZh: "", NationalEn: "", Tone: "moss"},
	{Key: "tree_frog", NameZh: "红眼树蛙", NameEn: "Red-eyed Tree Frog", Category: "common", NationalZh: "", NationalEn: "", Tone: "sage"},
	{Key: "monarch_butterfly", NameZh: "帝王蝶", NameEn: "Monarch Butterfly", Category: "common", NationalZh: "", NationalEn: "", Tone: "amber"},
	{Key: "dragonfly", NameZh: "蜻蜓", NameEn: "Emperor Dragonfly", Category: "common", NationalZh: "", NationalEn: "", Tone: "teal"},
	{Key: "honeybee", NameZh: "蜜蜂", NameEn: "Honeybee", Category: "common", NationalZh: "", NationalEn: "", Tone: "amber"},
	{Key: "seahorse", NameZh: "海马", NameEn: "Seahorse", Category: "common", NationalZh: "", NationalEn: "", Tone: "teal"},
	{Key: "golden_snub_nosed_monkey", NameZh: "川金丝猴", NameEn: "Golden Snub-nosed Monkey", Category: "uncommon", NationalZh: "中国", NationalEn: "China", Tone: "amber"},
	{Key: "south_china_tiger", NameZh: "华南虎", NameEn: "South China Tiger", Category: "uncommon", NationalZh: "中国", NationalEn: "China", Tone: "crimson"},
	{Key: "chinese_alligator", NameZh: "扬子鳄", NameEn: "Chinese Alligator", Category: "uncommon", NationalZh: "中国", NationalEn: "China", Tone: "moss"},
	{Key: "crested_ibis", NameZh: "朱鹮", NameEn: "Crested Ibis", Category: "uncommon", NationalZh: "中国", NationalEn: "China", Tone: "crimson"},
	{Key: "tibetan_antelope", NameZh: "藏羚羊", NameEn: "Tibetan Antelope", Category: "uncommon", NationalZh: "中国", NationalEn: "China", Tone: "sand"},
	{Key: "kiwi", NameZh: "几维鸟", NameEn: "Kiwi", Category: "uncommon", NationalZh: "新西兰", NationalEn: "New Zealand", Tone: "ochre"},
	{Key: "platypus", NameZh: "鸭嘴兽", NameEn: "Platypus", Category: "uncommon", NationalZh: "澳大利亚", NationalEn: "Australia", Tone: "teal"},
	{Key: "quokka", NameZh: "短尾矮袋鼠", NameEn: "Quokka", Category: "uncommon", NationalZh: "澳大利亚", NationalEn: "Australia", Tone: "amber"},
	{Key: "tasmanian_devil", NameZh: "袋獾", NameEn: "Tasmanian Devil", Category: "uncommon", NationalZh: "澳大利亚塔斯马尼亚", NationalEn: "Tasmania, Australia", Tone: "indigo"},
	{Key: "wombat", NameZh: "袋熊", NameEn: "Common Wombat", Category: "uncommon", NationalZh: "澳大利亚", NationalEn: "Australia", Tone: "sand"},
	{Key: "axolotl", NameZh: "美西螈", NameEn: "Axolotl", Category: "uncommon", NationalZh: "墨西哥", NationalEn: "Mexico", Tone: "crimson"},
	{Key: "komodo_dragon", NameZh: "科莫多巨蜥", NameEn: "Komodo Dragon", Category: "uncommon", NationalZh: "印度尼西亚", NationalEn: "Indonesia", Tone: "moss"},
	{Key: "ring_tailed_lemur", NameZh: "环尾狐猴", NameEn: "Ring-tailed Lemur", Category: "uncommon", NationalZh: "马达加斯加", NationalEn: "Madagascar", Tone: "slate"},
	{Key: "takin", NameZh: "羚牛", NameEn: "Bhutan Takin", Category: "uncommon", NationalZh: "不丹", NationalEn: "Bhutan", Tone: "ochre"},
	{Key: "vicuna", NameZh: "小羊驼", NameEn: "Vicu\u00f1a", Category: "uncommon", NationalZh: "秘鲁", NationalEn: "Peru", Tone: "sand"},
	{Key: "andean_condor", NameZh: "安第斯神鹫", NameEn: "Andean Condor", Category: "uncommon", NationalZh: "哥伦比亚 / 智利", NationalEn: "Colombia / Chile", Tone: "indigo"},
	{Key: "resplendent_quetzal", NameZh: "绿咬鹃", NameEn: "Resplendent Quetzal", Category: "uncommon", NationalZh: "危地马拉", NationalEn: "Guatemala", Tone: "teal"},
	{Key: "green_pheasant", NameZh: "绿雉", NameEn: "Green Pheasant", Category: "uncommon", NationalZh: "日本", NationalEn: "Japan", Tone: "sage"},
	{Key: "przewalski_horse", NameZh: "普氏野马", NameEn: "Przewalski's Horse", Category: "uncommon", NationalZh: "蒙古", NationalEn: "Mongolia", Tone: "sand"},
	{Key: "arabian_oryx", NameZh: "阿拉伯大羚羊", NameEn: "Arabian Oryx", Category: "uncommon", NationalZh: "阿曼 / 卡塔尔", NationalEn: "Oman / Qatar", Tone: "glacier"},
	{Key: "okapi", NameZh: "霍加狓", NameEn: "Okapi", Category: "uncommon", NationalZh: "刚果民主共和国", NationalEn: "DR Congo", Tone: "terracotta"},
	{Key: "pangolin", NameZh: "穿山甲", NameEn: "Sunda Pangolin", Category: "uncommon", NationalZh: "", NationalEn: "", Tone: "ochre"},
	{Key: "shoebill", NameZh: "鲸头鹳", NameEn: "Shoebill Stork", Category: "uncommon", NationalZh: "", NationalEn: "", Tone: "slate"},
	{Key: "secretary_bird", NameZh: "蛇鹫", NameEn: "Secretary Bird", Category: "uncommon", NationalZh: "苏丹", NationalEn: "Sudan", Tone: "crimson"},
	{Key: "atlantic_puffin", NameZh: "北极海鹦", NameEn: "Atlantic Puffin", Category: "uncommon", NationalZh: "冰岛", NationalEn: "Iceland", Tone: "cobalt"},
	{Key: "kakapo", NameZh: "鸮鹦鹉", NameEn: "Kakapo", Category: "uncommon", NationalZh: "新西兰", NationalEn: "New Zealand", Tone: "moss"},
	{Key: "harpy_eagle", NameZh: "角雕", NameEn: "Harpy Eagle", Category: "uncommon", NationalZh: "巴拿马", NationalEn: "Panama", Tone: "slate"},
	{Key: "philippine_eagle", NameZh: "菲律宾雕", NameEn: "Philippine Eagle", Category: "uncommon", NationalZh: "菲律宾", NationalEn: "Philippines", Tone: "ochre"},
	{Key: "caracal", NameZh: "狞猫", NameEn: "Caracal", Category: "uncommon", NationalZh: "", NationalEn: "", Tone: "terracotta"},
	{Key: "pallas_cat", NameZh: "兔狲", NameEn: "Pallas's Cat", Category: "uncommon", NationalZh: "", NationalEn: "", Tone: "steel"},
	{Key: "clouded_leopard", NameZh: "云豹", NameEn: "Clouded Leopard", Category: "uncommon", NationalZh: "", NationalEn: "", Tone: "amber"},
	{Key: "serval", NameZh: "薮猫", NameEn: "Serval", Category: "uncommon", NationalZh: "", NationalEn: "", Tone: "ochre"},
	{Key: "maned_wolf", NameZh: "鬃狼", NameEn: "Maned Wolf", Category: "uncommon", NationalZh: "", NationalEn: "", Tone: "terracotta"},
	{Key: "tarsier", NameZh: "眼镜猴", NameEn: "Philippine Tarsier", Category: "uncommon", NationalZh: "菲律宾", NationalEn: "Philippines", Tone: "amber"},
	{Key: "saiga_antelope", NameZh: "高鼻羚羊", NameEn: "Saiga Antelope", Category: "uncommon", NationalZh: "哈萨克斯坦", NationalEn: "Kazakhstan", Tone: "sand"},
	{Key: "leafy_seadragon", NameZh: "叶海龙", NameEn: "Leafy Seadragon", Category: "uncommon", NationalZh: "南澳大利亚", NationalEn: "South Australia", Tone: "teal"},
}

var animalSpeciesByKey = func() map[string]AnimalSpecies {
	m := make(map[string]AnimalSpecies, len(builtInAnimalSpecies))
	for _, s := range builtInAnimalSpecies {
		m[s.Key] = s
	}
	return m
}()

// BuiltInAnimalSpecies returns a defensive copy of the canonical animal catalog.
func BuiltInAnimalSpecies() []AnimalSpecies {
	out := make([]AnimalSpecies, len(builtInAnimalSpecies))
	copy(out, builtInAnimalSpecies)
	return out
}

// LookupAnimalSpecies returns the built-in species for key.
func LookupAnimalSpecies(key string) (AnimalSpecies, bool) {
	s, ok := animalSpeciesByKey[strings.TrimSpace(key)]
	return s, ok
}

// DefaultChannelIdentity computes a stable, deterministic animal assignment for
// channelID. Multiplier 37 is coprime with 135 (gcd(37, 135) = 1), giving a
// collision-free bijection across every 135 consecutive channel IDs; subsequent
// cycles append a numeric suffix so uncustomized channels stay distinct.
func DefaultChannelIdentity(channelID int) ResolvedChannelIdentity {
	n := len(builtInAnimalSpecies)
	zeroBased := channelID - 1
	if zeroBased < 0 {
		zeroBased = 0
	}
	idx := (zeroBased % n) * 37 % n
	cycle := zeroBased / n
	species := builtInAnimalSpecies[idx]
	nameZh := species.NameZh
	nameEn := species.NameEn
	if cycle > 0 {
		suffix := cycle + 1
		nameZh = fmt.Sprintf("%s %d", nameZh, suffix)
		nameEn = fmt.Sprintf("%s %d", nameEn, suffix)
	}
	return ResolvedChannelIdentity{
		ChannelID:     channelID,
		AnimalKey:     species.Key,
		DisplayName:   nameZh,
		DisplayNameEn: nameEn,
		Source:        IdentitySourceDefault,
		UpdatedAt:     0,
	}
}

func validateChannelIdentityName(raw string) (string, error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return "", nil
	}
	if utf8.RuneCountInString(trimmed) > maxChannelIdentityNameRunes {
		return "", ErrInvalidChannelIdentityName
	}
	for _, r := range trimmed {
		if unicode.IsControl(r) {
			return "", ErrInvalidChannelIdentityName
		}
	}
	return trimmed, nil
}

func channelIdentityDB(ctx context.Context) *gorm.DB {
	db := DB.Session(&gorm.Session{Logger: logger.Discard})
	if ctx != nil {
		db = db.WithContext(ctx)
	}
	return db
}

// Both kinds of owner use the same catalog and bilingual name rules. An account
// owns its default too, even if it has never been customized.
func defaultAccountIdentity(accountID int) ResolvedChannelIdentity {
	id := DefaultChannelIdentity(accountID)
	id.ChannelID, id.AccountID, id.Source = 0, accountID, IdentitySourceUpstream
	return id
}

func (id ResolvedChannelIdentity) customized(key, zh, en string, updatedAt int64) ResolvedChannelIdentity {
	species, ok := LookupAnimalSpecies(key)
	if !ok {
		return id
	}
	zh, en = strings.TrimSpace(zh), strings.TrimSpace(en)
	if id.AccountID == 0 {
		id.Source = IdentitySourceChannel
	}
	id.Customized, id.UpdatedAt = true, updatedAt
	id.AnimalKey = species.Key
	// Editors must distinguish a blank override from a resolved species name.
	id.CustomDisplayName, id.CustomDisplayNameEn = zh, en
	id.DisplayName = cmp.Or(zh, species.NameZh)
	id.DisplayNameEn = cmp.Or(en, zh, species.NameEn)
	return id
}

// ReadAdminChannelIdentities keeps channel metadata and ownership together
// when a channel is deleted or rebound while the admin list is loading.
func ReadAdminChannelIdentities(ctx context.Context, filterIDs []int) ([]*Channel, map[int]ResolvedChannelIdentity, error) {
	var channels []*Channel
	var identities map[int]ResolvedChannelIdentity
	err := withReadSnapshot(ctx, func(tx *gorm.DB) error {
		query := tx.Select("id", "name", "type", "status", "created_time").Order("id asc")
		if len(filterIDs) > 0 {
			query = query.Where("id IN ?", filterIDs)
		}
		if err := query.Find(&channels).Error; err != nil {
			return err
		}
		var err error
		identities, err = resolveChannelIdentitiesTx(tx, channels)
		return err
	})
	if err != nil {
		return nil, nil, err
	}
	return channels, identities, nil
}

// ResolveChannelIdentities reads ownership and both possible customizations in
// one snapshot. Only a binding for this generation hides the standalone row.
func ResolveChannelIdentities(ctx context.Context, channels []*Channel) (map[int]ResolvedChannelIdentity, error) {
	return resolveChannelIdentitiesTx(channelIdentityDB(ctx), channels)
}

func resolveChannelIdentitiesTx(db *gorm.DB, channels []*Channel) (map[int]ResolvedChannelIdentity, error) {
	resolved := make(map[int]ResolvedChannelIdentity, len(channels))
	ids := make([]int, 0, len(channels))
	created := make(map[int]int64, len(channels))
	for _, ch := range channels {
		if ch != nil && ch.Id > 0 {
			resolved[ch.Id] = DefaultChannelIdentity(ch.Id)
			ids = append(ids, ch.Id)
			created[ch.Id] = ch.CreatedTime
		}
	}
	if len(ids) == 0 {
		return resolved, nil
	}
	var rows []struct {
		ChannelIdentity
		CredentialUID string
		Account       UpstreamAccountIdentity `gorm:"embedded;embeddedPrefix:upstream_"`
	}
	table := db.NamingStrategy.TableName
	err := db.Table(table("Channel")+" AS c").
		Select(`c.id AS channel_id, c.created_time AS channel_created_time,
			i.animal_key, i.display_name, i.display_name_en, i.updated_at,
			a.credential_uid, `+upstreamIdentityColumns).
		Joins("LEFT JOIN "+table("UpstreamChannelBinding")+" AS b ON b.channel_id = c.id AND b.channel_created_time = COALESCE(c.created_time, 0)").
		Joins("LEFT JOIN "+table("UpstreamAccount")+" AS a ON a.id = b.account_id").
		Joins("LEFT JOIN "+table("UpstreamAccountIdentity")+" AS u ON u.account_id = a.id").
		Joins("LEFT JOIN "+table("ChannelIdentity")+" AS i ON a.id IS NULL AND i.channel_id = c.id AND i.channel_created_time = COALESCE(c.created_time, 0)").
		Where("c.id IN ?", ids).Scan(&rows).Error
	if err != nil {
		return nil, err
	}
	for _, row := range rows {
		if row.ChannelCreatedTime != created[row.ChannelID] {
			continue
		}
		id := resolved[row.ChannelID]
		if row.Account.AccountID > 0 {
			id = row.Account.resolve(row.Account.AccountID, row.CredentialUID)
			id.ChannelID = row.ChannelID
		} else {
			id = id.customized(row.AnimalKey, row.DisplayName, row.DisplayNameEn, row.UpdatedAt)
		}
		resolved[row.ChannelID] = id
	}
	return resolved, nil
}

func validateAnimalIdentity(key, zh, en string) (ChannelIdentity, error) {
	species, ok := LookupAnimalSpecies(key)
	if !ok {
		return ChannelIdentity{}, ErrInvalidAnimalKey
	}
	zh, err := validateChannelIdentityName(zh)
	if err != nil {
		return ChannelIdentity{}, err
	}
	en, err = validateChannelIdentityName(en)
	if err != nil {
		return ChannelIdentity{}, err
	}
	return ChannelIdentity{AnimalKey: species.Key, DisplayName: zh, DisplayNameEn: en}, nil
}

// Serialize against binding and re-verification before checking ownership. A
// direct channel write must never change a hidden customization while bound.
func withStandaloneChannel(ctx context.Context, channelID int, fn func(*gorm.DB, *Channel) error) error {
	if channelID <= 0 {
		return gorm.ErrRecordNotFound
	}
	if common.UsingMainDatabase(common.DatabaseTypeSQLite) {
		lock := sqliteChannelKeyLock(channelID)
		lock.Lock()
		defer lock.Unlock()
	}
	return channelIdentityDB(ctx).Transaction(func(tx *gorm.DB) error {
		var ch Channel
		if err := lockForUpdate(tx).Select("id", "created_time").First(&ch, channelID).Error; err != nil {
			return err
		}
		var count int64
		accounts := tx.Model(&UpstreamAccount{}).Select("id")
		if err := tx.Model(&UpstreamChannelBinding{}).Where("channel_id = ? AND channel_created_time = ? AND account_id IN (?)", ch.Id, ch.CreatedTime, accounts).Count(&count).Error; err != nil {
			return err
		}
		if count != 0 {
			return ErrChannelIdentityManaged
		}
		return fn(tx, &ch)
	})
}

func UpsertChannelIdentity(ctx context.Context, channelID int, animalKey, displayName, displayNameEn string) (ResolvedChannelIdentity, error) {
	rec, err := validateAnimalIdentity(animalKey, displayName, displayNameEn)
	if err != nil {
		return ResolvedChannelIdentity{}, err
	}
	err = withStandaloneChannel(ctx, channelID, func(tx *gorm.DB, ch *Channel) error {
		rec.ChannelID, rec.ChannelCreatedTime = ch.Id, ch.CreatedTime
		rec.UpdatedAt = time.Now().Unix()
		return tx.Clauses(clause.OnConflict{
			Columns:   []clause.Column{{Name: "channel_id"}},
			DoUpdates: clause.AssignmentColumns([]string{"channel_created_time", "animal_key", "display_name", "display_name_en", "updated_at"}),
		}).Create(&rec).Error
	})
	if err != nil {
		return ResolvedChannelIdentity{}, err
	}
	return DefaultChannelIdentity(channelID).customized(rec.AnimalKey, rec.DisplayName, rec.DisplayNameEn, rec.UpdatedAt), nil
}

func DeleteChannelIdentity(ctx context.Context, channelID int) (ResolvedChannelIdentity, error) {
	err := withStandaloneChannel(ctx, channelID, func(tx *gorm.DB, ch *Channel) error {
		return tx.Where("channel_id = ?", ch.Id).Delete(&ChannelIdentity{}).Error
	})
	if err != nil {
		return ResolvedChannelIdentity{}, err
	}
	return DefaultChannelIdentity(channelID), nil
}
