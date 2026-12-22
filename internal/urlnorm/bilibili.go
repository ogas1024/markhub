package urlnorm

import (
	"fmt"
	"strconv"
	"strings"
)

const (
	bilibiliTable   = "FcwAPNKTMug3GV5Lj7EJnHpWsx4tb8haYeviqBz6rkCy12mUSDQX9RdoZf"
	bilibiliMaxAID  = uint64(1) << 51
	bilibiliXORCode = uint64(23442827791579)
	bilibiliBase    = uint64(58)
)

// AVToBV converts a numeric Bilibili av ID (aid) to its canonical BV1... identifier.
func AVToBV(aid uint64) (string, error) {
	if aid == 0 || aid >= bilibiliMaxAID {
		return "", fmt.Errorf("invalid bilibili aid: %d", aid)
	}
	buf := []byte("BV1000000000")
	bvIdx := len(buf) - 1
	tmp := (bilibiliMaxAID | aid) ^ bilibiliXORCode
	for tmp > 0 {
		buf[bvIdx] = bilibiliTable[tmp%bilibiliBase]
		tmp /= bilibiliBase
		bvIdx--
	}
	buf[3], buf[9] = buf[9], buf[3]
	buf[4], buf[7] = buf[7], buf[4]
	return string(buf), nil
}

func normalizeBilibiliVideoID(raw string) (string, error) {
	if strings.HasPrefix(raw, "BV") {
		return raw, nil
	}
	lower := strings.ToLower(raw)
	if digits, ok := strings.CutPrefix(lower, "av"); ok {
		aid, err := strconv.ParseUint(digits, 10, 64)
		if err != nil {
			return "", fmt.Errorf("parse bilibili av id %q: %w", raw, err)
		}
		return AVToBV(aid)
	}
	return "", fmt.Errorf("unrecognized bilibili video id %q", raw)
}
