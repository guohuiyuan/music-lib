package qq

import (
	"crypto/sha256"
	"encoding/json"
	"errors"
	"strings"
	"sync"

	"github.com/guohuiyuan/music-lib/model"
)

var (
	errLoginUnconfirmed      = errors.New("未能确认 QQ 音乐登录状态，请重新扫码登录")
	errMembershipUnavailable = errors.New("未能查询 QQ 音乐会员状态，重新登录或重启服务后可重试")
	errQualityUnavailable    = errors.New("QQ 音乐音质查询失败，重新登录或重启服务后可重试")
)

type accountProbe struct {
	done       chan struct{}
	vip        bool
	accountErr error
	options    []model.AudioQualityOption
	qualityErr error
}

// 设置、搜索可能各自创建客户端。只缓存 Cookie 摘要和能力，不保存播放地址。
var accountProbes sync.Map // [32]byte -> *accountProbe

// IsVipAccount 与 AvailableQualityOptions 共用一次请求。仅会员接口决定 VIP 身份。
func (q *QQ) IsVipAccount() (bool, error) {
	if strings.TrimSpace(q.cookie) == "" {
		return false, nil
	}
	p := q.probeAccount()
	if p.vip {
		return true, nil
	}
	return false, p.accountErr
}

// QualityWarning 返回登录或会员查询的提示，不影响已验证的基础音质。
func (q *QQ) QualityWarning() string {
	if err := q.probeAccount().accountErr; err != nil {
		return err.Error()
	}
	return ""
}

func (q *QQ) probeKey() [32]byte {
	return sha256.Sum256([]byte(strings.TrimSpace(q.cookie)))
}

func (q *QQ) probeAccount() *accountProbe {
	entry, loaded := accountProbes.LoadOrStore(q.probeKey(), &accountProbe{done: make(chan struct{})})
	p := entry.(*accountProbe)
	if loaded {
		<-p.done
		return p
	}
	defer close(p.done)
	q.loadAccountProbe(p)
	return p
}

func (q *QQ) loadAccountProbe(p *accountProbe) {
	configured := strings.TrimSpace(q.cookie) != ""
	// 登录状态与两首样曲的各档地址一次查完，会员标志不代表某个档位可用。
	mids := []string{qqQualityProbeSongMID}
	if configured {
		mids = append(mids, qqPaidProbeSongMID)
	}
	resp, err := q.fetchQuality(mids, qqQualityCandidates, configured)
	if err != nil {
		p.qualityErr = errQualityUnavailable
		if configured {
			p.accountErr = errMembershipUnavailable
		}
		return
	}
	if configured {
		p.vip, p.accountErr = resp.membership()
	}
	urls, err := resp.urls()
	if err != nil {
		p.qualityErr = errQualityUnavailable
		return
	}
	p.options = availableQualityOptionsFromPurls(mids, urls)
}

type accountResponse struct {
	Login json.RawMessage
	Vip   json.RawMessage
}

func (r accountResponse) membership() (bool, error) {
	// 分开解析，会员接口字段异常时仍可使用同一响应中的音质结果。
	var login struct{ Code *int }
	var vip struct {
		Code *int
		Data struct {
			Identity struct{ VIP, SVIP *int }
			SVIP     int
		}
	}
	loginOK := json.Unmarshal(r.Login, &login) == nil && login.Code != nil
	vipOK := json.Unmarshal(r.Vip, &vip) == nil && vip.Code != nil && *vip.Code == 0
	id := vip.Data.Identity
	member := vipOK && ((id.VIP != nil && *id.VIP > 0) || (id.SVIP != nil && *id.SVIP > 0) || vip.Data.SVIP > 0)
	if (loginOK && *login.Code == 1000) || (vip.Code != nil && *vip.Code == 1000) {
		return member, errLoginUnconfirmed
	}
	if member {
		return true, nil
	}
	if !vipOK || !loginOK || *login.Code != 0 || id.VIP == nil {
		return false, errMembershipUnavailable
	}
	return false, nil
}
