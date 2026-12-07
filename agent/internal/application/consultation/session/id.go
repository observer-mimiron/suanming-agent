// 本文件属于咨询会话层，定义可跨请求与持久化使用的会话标识规则。
// HTTP 入口和文件存储都通过这一合同校验调用方传入的标识。
package session

import (
	"fmt"
	"regexp"
	"strings"
)

var validSessionIDPattern = regexp.MustCompile(`^[A-Za-z0-9_-]{1,64}$`)

// ValidateSessionID 校验 HTTP 和文件存储共用的会话标识，非法值返回错误。
func ValidateSessionID(id string) error {
	id = strings.TrimSpace(id)
	if id == "" {
		return fmt.Errorf("session id is required")
	}
	if id == "." || id == ".." || !validSessionIDPattern.MatchString(id) {
		return fmt.Errorf("session id %q is invalid", id)
	}
	return nil
}
