package server

// Server-generated text (alerts, e-mail, API errors) is written in English;
// with `language: zh` in the config it is shown in Chinese.

var lang string // set from Config.Language by New

func tr(s string) string {
	if lang == "zh" {
		if t, ok := zhText[s]; ok {
			return t
		}
	}
	return s
}

var zhText = map[string]string{
	"Connection IP changed from %s to %s":                             "连接 IP 从 %s 变为 %s",
	"Agent update to %s failed: %s":                                   "客户端更新到 %s 失败：%s",
	"Agent installed %s and is restarting":                            "客户端已安装 %s，正在重启",
	"Offline: no report for over %s":                                  "离线：超过 %s 没有上报",
	"CPU above the limit for %s: over %.0f%%":                         "CPU 持续 %s 高于 %.0f%%",
	"Memory above the limit for %s: over %.0f%%":                      "内存持续 %s 高于 %.0f%%",
	"[alert] %s: %s":                                                  "【告警】%s：%s",
	"[resolved] %s: %s":                                               "【恢复】%s：%s",
	"Disk %s is %.0f%% full":                                          "硬盘 %s 已用 %.0f%%",
	"Disk %s uses %.0f%% of its inodes":                               "硬盘 %s inode 已用 %.0f%%",
	"Service %s failed":                                               "服务 %s 失败",
	"Container %s is unhealthy: %s":                                   "容器 %s 异常：%s",
	"WireGuard %s peer %s… has not completed a handshake for over %s": "WireGuard %s 对端 %s… 超过 %s 没有握手",
	"[notice] %s: %s":                                                 "【通知】%s：%s",
	"[fleetd] %d alert changes: %s and more":                          "[fleetd] %d 条告警变化：%s 等",
	"\n\nTime: ":                                                      "\n\n时间：",
	"Invalid public key":                                              "公钥格式错误",
	"Too many failed sign-ins. Try again in 15 minutes.":              "登录失败次数过多，请 15 分钟后再试",
	"Wrong username, password or code":                                "用户名、密码或验证码错误",
	"Not signed in":                                                   "未登录",
	"CSRF check failed":                                               "CSRF 校验失败",
	"Invalid signature":                                               "签名无效",
	"Malformed command":                                               "命令格式错误",
	"Terminal":                                                        "终端",
	"Action ":                                                         "动作 ",
	"None of the command's target machines exist":                     "命令的目标机器都不存在",
	"This command was already submitted":                              "这条命令已经提交过",
	"Send failed: ":                                                   "发送失败：",
	"Machine is offline":                                              "机器不在线",
	"Malformed request":                                               "格式错误",
	"This signature was already used":                                 "这次签名已经用过",
	"Closed":                                                          "已关闭",
	"Browser disconnected":                                            "浏览器连接中断",
	"Agent disconnected":                                              "客户端连接断开",
	"File too large":                                                  "文件过大",
	"Signature check failed: ":                                        "签名校验失败：",
	"Not a fleetd release: ":                                          "不是 fleetd 发布包：",
	"%s (%s) was already uploaded":                                    "%s (%s) 已经上传过",
	"No such release":                                                 "发布包不存在",
}
