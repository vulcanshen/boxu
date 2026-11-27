# boxu

<p align="center"><img src="docs/icon.svg" width="128" alt="boxu icon" /></p>

[![Release](https://img.shields.io/github/v/release/vulcanshen/boxu)](https://github.com/vulcanshen/boxu/releases)
[![License](https://img.shields.io/github/license/vulcanshen/boxu)](LICENSE)

**Language**: [English](README.md) · 繁體中文

**每一種 container runtime，都在同一個終端機畫面裡。**

boxu 把你的 container 引擎裡有什麼，一種一種列出來：compose project、pod、container、image、network、volume；cursor
勾選的每個 context 都列在同一份清單裡。Docker 的 context 它會自己找到（Docker Desktop、OrbStack、Colima、Rancher
Desktop、用 ssh 連的遠端），引擎裡的東西一變，清單就跟著變。支援 Apple 的 `container`、Docker、Podman、
containerd（透過 `nerdctl`）與 CRI-O（透過 `crictl`）。

![boxu：左邊是種類，旁邊是 cursor 那個種類的清單，下面是明細](docs/demo.gif)

## 特色

- **種類的清單固定不變**：Compose、Pods、Containers、Images、Networks、Volumes、Contexts。cursor 一移動，旁邊的清單就跟著換。
- **明細就在清單下面**：cursor 那一項的內容分成幾個分頁：container 最前面是 log，會一直跟著最新的一行，再來是 relatives、info。
- **relatives**：一個 container 用了哪些東西（image、network、volume、所屬的 compose project），以及一個 image、network、
  volume 被哪些 container 用。在上面按 `Enter` 就跳到那一項，按 `Esc` 回到原處。
- **compose project**：在 project 上按 `Enter`，進去看它的 container。
- **看到就能動手**：container 可以 start、stop、restart、刪除，也可以進 shell、用瀏覽器打開它對外的 port；compose project
  可以 up、down、restart、pull；image 可以重新 pull、刪除；沒人用的東西可以一個一個刪，或一次清掉。會刪東西的動作都會先問。
- **Monitor：一個畫面同時看好幾個 log**：把 container 釘上去（也可以把一個 compose project 的全部釘上去），它們的 log 就並排
  在一起，一頁最多四格（按 `L` 設定幾格），每一格都跟著最新的一行。container 結束，那一格就讓出來；同名的再跑起來，會回到原本的位置。釘了哪些、
  怎麼排，下次打開都還在。
- **一次看好幾個 context**：按 `C` 勾選要看哪些；勾了不只一個時，每份清單都會標出那一列來自哪個 context，兩個 context
  指到同一個引擎時只列一次。
- **看得出誰在用**：image、network、volume 都寫著有幾個 container 在用，沒人用的那幾列會變暗。
- **隨時是最新的**：boxu 訂閱每個引擎的事件，清單自己會更新。
- **手動新增 context**：遠端的引擎或別的 socket，用表單填；存之前可以先測試連線。
- **context 有狀況會說原因**：沒在跑、權限不足或連不上，並附上解法。
- **兩個畫面**：`[B]rowse` 用來瀏覽，`[M]onitor` 用來看釘選的 container 的 log。
- **terminu 家族共通的按鍵**：`Space` 列出這裡能做什麼，`?` 列出這裡能按的每個鍵。

## 安裝

### 前置需求

- macOS 或 Linux（WSL 也可以）。
- 終端機要用 [Nerd Font](https://www.nerdfonts.com) 字型：icon 與外框都是 Nerd Font 的字。
- 支援 truecolor（24-bit 色）的終端機：淡化的顏色與每一層的顏色，在 256 色下分不出來。
- 終端機至少 60 欄寬、32 列高；比這小時，boxu 只顯示名稱、需要的大小和怎麼離開，視窗拉大後畫面原樣回來。

boxu 啟動時會自己量一個 icon、一個 powerline 符號各佔幾格，`boxu iconwidth` 會印出量到的結果。量錯時可以自己指定：

| 變數 | 設定什麼 |
|---|---|
| `BOXU__ICON_WIDTH` | 一個 icon 佔幾格，只給 boxu |
| `BOXU__POWERLINE_WIDTH` | 一個 powerline 符號佔幾格，只給 boxu |
| `TERMINU__ICON_WIDTH` | 一個 icon 佔幾格，terminu 家族共用：設一次，家族每個 app 都讀得到 |
| `TERMINU__POWERLINE_WIDTH` | 一個 powerline 符號佔幾格，terminu 家族共用 |
| `LC_TERMINU_ICON_WIDTH` | 一個 icon 佔幾格，由有 ssh 的家族 app 連線時帶過來 |
| `LC_TERMINU_POWERLINE_WIDTH` | 一個 powerline 符號佔幾格，由有 ssh 的家族 app 連線時帶過來 |

icon 與 powerline 符號各自照表上的順序，用第一個有設定的；都沒設才自己量。在家族 app 的終端機裡執行時，外層的 app 會替
boxu 設好 `TERMINU__` 那兩個；從家族 app 用 ssh 連過來時，拿到的是 `LC_TERMINU_` 那兩個。

### Homebrew

```sh
brew install vulcanshen/tap/boxu
```

### 安裝腳本

```sh
curl -fsSL https://raw.githubusercontent.com/vulcanshen/boxu/main/install.sh | sh
```

不需要 sudo：裝在 `~/.local/bin`。

### 第一次啟動

boxu 打開就是 `[B]rowse` 畫面，cursor 停在 Containers，並勾選找得到、連得上的每個 context；要換成別的組合，按 `C`
勾選。在你動手改任何東西之前，boxu 不會寫任何檔。

### 更新

```sh
boxu update
```

當初怎麼裝的就怎麼更新：用 Homebrew，或下載最新的 release。

### 移除

```sh
brew uninstall boxu
```

用安裝腳本裝的：

```sh
curl -fsSL https://raw.githubusercontent.com/vulcanshen/boxu/main/uninstall.sh | sh
```

## 快速開始

1. 執行 `boxu`。
2. 按 `j`、`k` 在種類之間移動，旁邊的清單會跟著換。
3. 按 `Enter` 或 `Tab` 到清單上，按 `/` 篩選，按 `Space` 看那裡能做什麼。
4. 按 `C` 勾選要看哪些 context。
5. 在 container 上按 `p` 把它釘到 Monitor，再按 `M` 到 Monitor 畫面看它的 log；按 `B` 回來。
6. 按 `q` 離開。

## 使用方式與按鍵

```
boxu              start
boxu version      print the version (-v, --version)
boxu help         print the command-line usage (-h, --help)
boxu update       update boxu to its latest release
boxu iconwidth    print how many cells an icon and a powerline symbol take
```

家族每個 app 都一樣的鍵：

| 鍵 | 做什麼 |
|---|---|
| `Space` | 這裡能做什麼：對這一項、對這個 panel、對整個 app |
| `?` | 這裡能按的每個鍵 |
| `!` | App Log：做過的事與出問題的事，最新的在最下面 |
| `Tab`、`1`–`9` | 下一個 panel；按編號直接跳到那個 panel |
| `j\|k`、`h\|l` | 移動；`h\|l` 切換分頁；過了最後一個會回到第一個 |
| `u\|d`、`gg\|G` | 上下半頁；到最上面、最下面 |
| `/` | 邊打字邊篩選清單 |
| `>` `<` `+` `-`、`=` | 讓 panel 變寬、變窄、變高、變矮；把這個畫面的版面調回預設 |
| `Enter` | 做最直覺的事：在種類上，是到它的清單 |
| `Esc` | 關掉最上面的 popup，或回上一層；不會離開 boxu |
| `q` | 離開 |

boxu 自己的鍵：

| 鍵 | 哪裡 | 做什麼 |
|---|---|---|
| `B`、`M` | 任何地方 | `[B]rowse` 與 `[M]onitor` 畫面 |
| `C` | 任何地方 | 勾選要看哪些 context |
| `z` | 任何地方 | 放大：只顯示目前的 panel；再按一次回到全部 |
| `s`、`t`、`r` | container、pod | start、stop、restart |
| `S`、`o` | container | 進 container 的 shell；用瀏覽器打開它對外的 port |
| `U`、`r`、`P` | compose project | up、restart、pull |
| `P` | image | 重新 pull 這個 image |
| `x` | 清單 | 刪除，會先問；在 compose project 上是 down（`X` 連 volume 一起刪） |
| `X` | image、network、volume | 清理：沒有 tag 的 image、沒人用的 network 或 volume 全部刪掉，會先問 |
| `p` | container、compose project、pod | 釘到 Monitor：這個 container，或那一組正在跑的全部 |
| `Enter` | 清單 | 在 compose project 或 pod 上，進去看它的 container（`Esc` 出來）；其他項目則是到它的明細 |
| `A`、`e`、`T` | context | 手動新增 context；編輯自己加的；測試連線 |
| `Enter` | 明細 | 在 info 與 log 上，打開來捲動、搜尋（`/`）、複製（`v`、`y`）；在 relatives 的一列上，跳到那一項（`Esc` 回來） |

在 Monitor 畫面上：

| 鍵 | 做什麼 |
|---|---|
| `h\|l`、`j\|k` | 換到左邊、右邊、下面、上面那一格；在一頁的邊上再按，`l` 翻到下一頁，`h` 回上一頁 |
| `Enter` | 把這一格的 log 打開來捲動、搜尋（`/`）、複製（`v`、`y`）；新的 log 照樣會進來 |
| `z` | 放大：只看這一格；再按一次回到整頁 |
| `PgUp\|PgDn`、`gg\|G` | 上一頁、下一頁；第一頁、最後一頁。框的右下角寫著現在是第幾頁，例如 `2 of 3` |
| `1`–`9` | 直接跳到那一頁 |
| `D` | 拖曳：拿起這一格，用 `h\|l`、`j\|k` 搬動，`Enter` 放下，`Esc` 放回原位 |
| `m` | 把這一格移到最前面 |
| `p` | 取消釘選 |
| `P` | 全部取消釘選，會先問 |
| `L` | 一頁顯示幾格：1 到 4 |

## 設定與資料存放位置

| 什麼 | 位置 | 用什麼改位置 |
|---|---|---|
| 設定 | `~/.config/boxu/config.yaml`（`$XDG_CONFIG_HOME/boxu`） | `BOXU__CONFIG` |
| 狀態 | `state.yaml`，跟設定放在一起 | `BOXU__STATE` |
| 資料 | `~/.boxu/` | `BOXU__DATA` |

- `config.yaml` 由你自己寫，boxu 只讀不寫。家族共用的設定 key 裡，boxu 會讀 `input_tab_width`（預設 `4`）：log 裡的一個
  tab 畫成幾格。
- `state.yaml` 記著你勾選的 context，以及你把 panel 之間的線移到哪裡。刪掉它，boxu 就回到預設。
- 資料目錄放的是你替 boxu 挑的東西：`contexts.yaml` 是你手動加的 context；`pins.yaml` 記著釘在 Monitor 上的 container（認 context 與名稱）以及你排的順序。

boxu 讀不了的檔絕不會被蓋掉：它會先問你要不要把檔移成 `.bak`。

## 限制

- CRI-O 只能看、不能改：它的 container 歸 kubelet 管，boxu 改了也會被它改回去。
- 進 container 的 shell、開瀏覽器、compose 的操作，用的是引擎自己的指令（`docker`、`podman`、`container`、`nerdctl`、`crictl`），`PATH`
  上要找得到；compose project 要 up 或 pull 時，它的 compose 檔還要在原本的位置。containerd 不記 compose 檔在哪，所以它的
  project 只能 restart 與 down，不能 up 或 pull。
- Monitor 一頁最多四格，太長的 log 會在格子邊緣被截掉：要看完整的一行，按 `z` 放大或按 `Enter` 打開。
- 只支援 macOS 與 Linux（WSL 也可以），沒有 Windows 版。

## 相關連結

- [CHANGELOG](CHANGELOG.md)

## terminu family

boxu 遵循 terminu design：

- [terminu design](https://github.com/vulcanshen/terminu)：家族的設計規範
- [terminu-go](https://github.com/vulcanshen/terminu-go)：boxu 用的 Go 函式庫
- [terminu-harness](https://github.com/vulcanshen/terminu-harness)：照 terminu design 做 app 的 Claude Code plugin

## License

[GPL-3.0](LICENSE)
