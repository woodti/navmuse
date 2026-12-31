# 缪斯导航 NavMuse

做一个好看、好分享的导航：网站、X 账号、Telegram 频道，粘贴链接就能排好。可以自己部署，也可以开放注册给别人用。

在线使用：[nav.wooddata.cn](https://nav.wooddata.cn)。没有服务器？用 [Astro 静态模板](https://github.com/woodti/navmuse-astro) 免费部署。

## 功能
- 粘贴多行链接批量添加，识别 `@账号`、`t.me/频道` 和网址；网站和 Telegram 自动填标题、简介和图标
- 分组、标签、拖拽排序、自动保存、实时预览、导入浏览器书签
- 三套主题（粉刊、夜刊、黄页）和三种版式（图文、名录、头像墙），可以把条目设为“编辑推荐”放大展示
- 访客点赞、按热度排序；作者看 30 天访问和点击；自动生成分享图；创作者主页
- 别人可以一键复制你的导航，也可以推荐内容，你同意后才显示
- 广场展示需要管理员审核；支持举报、封禁导航和用户
- 每个公开导航都能导出 JSON，在另一个 NavMuse 里恢复

## 运行
需要 Go 1.26+ 和 Node 20+。

    make web build
    ./bin/navmuse set-admin --username admin        # 从标准输入读密码
    ./bin/navmuse import --owner admin seed/x-ai.json   # 可选：示例导航
    NAVMUSE_INSECURE_COOKIE=1 ./bin/navmuse serve    # http://127.0.0.1:8798

Docker：

    docker build -t navmuse .
    docker run --rm -it -v navmuse:/data navmuse set-admin --username admin
    docker run -d --name navmuse -p 127.0.0.1:8798:8798 -v navmuse:/data -e NAVMUSE_URL=https://nav.example.com navmuse

正式使用要放在 HTTPS 反向代理后面，并由代理设置 `X-Real-IP`（限流按它区分访客）。

| 环境变量 | 默认 | 作用 |
|---|---|---|
| `NAVMUSE_URL` | `http://127.0.0.1:8798` | 对外网址，用于分享信息和 sitemap |
| `NAVMUSE_ADDR` | `127.0.0.1:8798` | 监听地址 |
| `NAVMUSE_DB` | `data/navmuse.db` | 数据库，备份这一个库即可 |
| `NAVMUSE_SIGNUP` | 关闭 | 设为 `open` 开放注册 |
| `NAVMUSE_SOURCE` | 本项目仓库 | 页脚的源码链接。改了代码再给别人用，要改成你自己的源码地址；`none` 隐藏 |
| `NAVMUSE_FETCH` | `1` | 设为 `0` 则不向外请求标题和图标 |
| `NAVMUSE_INSECURE_COOKIE` | 关闭 | 只在本机用 HTTP 调试时设为 `1` |

## 说明
- 没上广场的导航凭链接能打开，但带 `noindex`，不进搜索引擎。通过审核后再改内容不会重新审核，靠举报兜底。
- X 头像来自 unavatar.io，逐个慢速抓取并存在本地；被限流时停一小时，没有头像就显示首字。
- 抓取用户填写的网址时只允许公网地址的 80/443 端口。

## 备份
`navmuse backup FILE` 可以在运行时导出一份完整的数据库。`deploy/navmuse-backup.*` 是每天自动备份、保留 14 份的 systemd 配置。恢复时停掉服务，用备份替换数据库文件，并删掉同名的 `-wal` 和 `-shm` 文件。

## 字体
标题使用思源宋体（Noto Serif SC），SIL Open Font License 1.1，协议见 `static/font/LICENSE`。

## 测试
`make test` 跑后端测试，`make web e2e` 用无头 Chromium 跑完整流程。

## 协议
代码以 [AGPL-3.0](LICENSE) 开源：修改后给别人在线使用，也要向用户提供对应源码。项目名称和 Logo 不在授权范围内。
