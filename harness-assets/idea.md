# boxu

> terminu 家族的 container TUI：Docker、Podman、Apple `container`、containerd、CRI-O 都在同一個畫面裡看和操作，取代 lazydocker。

## 要解決的問題

- gittu 已經取代了 lazygit，下一個是 lazydocker。從 lazygit、lazydocker 到自己做 terminu 家族，繞了一圈，lazydocker 是這一圈的節點。
- lazydocker（53k★，最後一版是 2026-04 的 v0.25.2，開著 312 個 issue）體驗粗糙；dry、oxker 各有缺；ctop 只看資源用量，2024 年後沒再更新。
- 四個目標：
  1. 看得到 docker compose 的 project。
  2. 一個畫面同時看好幾個 container 的 log。
  3. 像 kbu 的 relatives 一樣，看得到哪些 network、volume 正在被用、被哪些 container 用。
  4. terminu 的體驗。
- 名字：box 是容器的統稱，不綁 docker 或 container。GitHub、Homebrew 都沒撞名。

## 核心功能（已定）

### Context（連到哪個端點；runtime 是它的屬性）

- [ ] 五種 runtime 全接。Apple `container` 中間停過一次（user 2026-11-26：「我們先不支援 apple container 吧，那個感覺還在混亂中」），v0.1.0 發版後又接回來（user 2026-11-27：「我安裝了 apple container 了，可以測試了」）：有 network、volume，沒有 compose、pod；沒有 socket，只能自動偵測（`PATH` 上有 `container`），走它的 CLI 的 JSON 輸出：

  | Runtime | 群組 | 備註 |
  |---|---|---|
  | Docker（含 Docker Desktop、OrbStack、Colima、Rancher Desktop、ssh 遠端） | Compose | Docker API |
  | Podman | Compose、Pods | 相容 API 加 libpod API（讀 pod）；自己算一個 runtime，不跟 Docker 混 |
  | containerd | Compose（nerdctl） | network、volume、compose 靠 nerdctl 的設定 |
  | CRI-O | Pods | 沒有 network、volume（由 CNI 管、只有 mount） |

- [ ] **containerd 一個 namespace 就是一個 context**。containerd 的 namespace 是「誰的東西」的整個世界（Docker 用 `moby`、Kubernetes 用 `k8s.io`、nerdctl 預設 `default`），連 image 都分開；不是 k8s 的 namespace，也不是 compose 那種群組。偵測到 Docker 就跳過 `moby`（從 Docker 那邊看），`k8s.io` 改從 CRI 那邊看（才有 pod 資訊）。
- [ ] **可以複選**，照 kbu 的 namespace 選單：
  - `C` 打開勾選選單，可以全選，記住勾選。
  - chip 列右邊的 statusbar 寫 `[C]ontext: orbstack +2`。
  - 第一次開啟：存在而且連得上的 context 都勾（user 2026-11-26：「應該是存在且可以存取的 context 預設就勾選」；原本是只勾本機的）。
- [ ] **每個勾選的 context 各自開連線、各自訂閱事件**，在記憶體裡合成清單：
  - 不輪流切換，不改 `docker context use` 或 `DOCKER_CONTEXT`；需要呼叫 CLI 時（例如進 shell）在那一條指令加 `--context`。
  - 沒有事件串流的 runtime（CRI-O 可能沒有）就定時重讀。
- [ ] 勾兩個以上時，各清單多一欄 CONTEXT，前面放 runtime 的 Nerd Font 圖示。
- [ ] 同一個引擎被兩個 context 指到（例如 Mac 上 docker 的 `default` 和 `desktop-linux`），用引擎自己回報的 ID 判斷，只列一次。
- [ ] ssh 的 context 連不上：清單上方標一列錯誤，其他 context 照常顯示。
- [ ] **自動偵測只找標準位置**：
  - Docker：`~/.docker/contexts/`、`DOCKER_HOST`、預設 socket。
  - Podman：connection 設定、預設 socket（Linux rootless 是 `$XDG_RUNTIME_DIR/podman/podman.sock`）。
  - containerd：`/run/containerd/containerd.sock`，連上後列出 namespace。
  - CRI-O：`/var/run/crio/crio.sock`、`/etc/crictl.yaml` 的 `runtime-endpoint`。
  - 開啟時、按 `C` 時、切到 Contexts 種類時重新偵測。
- [ ] **連線狀態**：已連上／沒在跑（附怎麼啟動）／權限不足（附解法：sudo 或加群組）／連不上。不能只顯示一片空白。
- [ ] **手動新增**：Contexts 種類裡 `[A]dd`（也在 Space 選單），表單照 sshu 新增 host 的操作；欄位 Name、Runtime（docker／podman／containerd／CRI-O）、Address（`unix://`、`ssh://`、`tcp://`）、Namespace（containerd 才有）；`[Test]` 先連一次再存；存進 boxu 的 `config.yaml`。Apple `container` 沒有 socket，只能自動偵測。
- [ ] 自動偵測到的唯讀（設定屬於 docker、podman 自己）；手動加的可以編輯、刪除（先問）。清單標出「自動／手動」。

### 畫面：`[B]rowse` 和 `[M]onitor`

多畫面 app，照 tdp screen.3 的 chip 列切換（字母鍵，或 Space 選單最後一列的全域操作）。

```
 [B]rowse  [M]onitor                                                         [C]ontext: orbstack +2
━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━
┌[1] KINDS───────┐┏[2] CONTAINERS━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━┓
│ 󰡨 Compose    3 │┃ NAME            CONTEXT      STATUS     IMAGE              PORTS        OWNER    ┃
│   Pods         │┃ shop-web-1      orbstack     running    shop/web:dev       8080→80      shop     ┃
│   Containers 12│┃ shop-db-1       orbstack     running    postgres:16        5432         shop     ┃
│   Images     40│┃ api             podman-mach  exited 1   api:latest                               ┃
│   Networks    5│┃                                                                                  ┃
│   Volumes     8│┃                                                                                  ┃
│   Contexts    7│┃                                                                                  ┃
└────────────────┘┗━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━┛
┌[3] shop-web-1 ─────────────────────────────────────────────────────────────── info  relatives  log ┐
│ 10:42:01 GET /api 200                                                                              │
│ 10:42:03 GET /cart 500                                                                             │
└────────────────────────────────────────────────────────────────────────────────────────────────────┘
```

### Browse

- [ ] **三個 panel**：上排 `[1] KINDS`（小欄）＋ `[2]` 清單，下排 `[3]` 全寬。[2] 跟著 [1] 的游標，[3] 跟著 [2] 的游標（tdp L5）。
- [ ] **[1] Kinds 是固定清單**，不跟著 context 變：Compose、Pods、Containers、Images、Networks、Volumes、Contexts；每個種類旁顯示數量。
  - 勾選的 context **全都不支援**某種類 → 那個種類變暗，[2] 用一句話說明原因（例：「勾選的 context 都沒有 pod：只有 Podman 和 CRI-O 有。按 `[C]` 勾選」）。
  - 支援但現在沒有東西 → 正常亮著，[2] 是一般的空清單（tdp 空狀態）。
- [ ] **Enter 照 kbu「做最直覺的事」**：
  - Compose、Pod 那一列：往下鑽到它的 container。
  - Container、Image、Network、Volume 那一列：focus 到 [3]。
- [ ] **[3] 的分頁（`h|l` 切換）**：
  - Container：log／relatives／info。
  - Image、Network、Volume：relatives／info。
  - 順序是 user 2026-11-26 定的：「panel 3, tab 順序，logs > relatives > info」（原本是 info／relatives／log）。
  - 停在哪個 tab（user 2026-11-26）：「每次都預設是 LOG, 當次有切換就記住，但是重啟一樣是 LOGS」。
  - Browse 的 `p` 寫在 [2] 的提示列（user 2026-11-26：「p:pin 可以放到 hint」）。
- [ ] **relatives**：
  - container 的 relatives 列出它的 image、network、volume，以及屬於哪個 compose project 或 pod。
  - image、network、volume 的 relatives 列出在用它的 container。
  - 在 relatives 上按 Enter：[1]、[2] 跳到那個物件所在的種類和那一列，[3] 跟著換；`Esc` 退回原位。不做 kbu 的麵包屑選單。
- [ ] **log**：跟著最新的一行、往上捲就暫停、`G` 再跟上（照 kbu）。
- [ ] `z` 放大目前的 panel（照 kbu）。
- [ ] **各種類的欄位**（窄的時候「永遠保留」的欄位不藏，其他照「藏欄順序」從左到右依序藏）：

  | 種類 | 欄位 | 永遠保留 | 藏欄順序 |
  |---|---|---|---|
  | Compose | NAME、CONTEXT、STATUS（`3/4 running`）、COMPOSE FILE、CREATED | NAME、STATUS | CREATED → COMPOSE FILE |
  | Pods | NAME、CONTEXT、STATUS、CONTAINERS（`2/2`）、CREATED | NAME、STATUS | CREATED → CONTAINERS |
  | Containers | NAME、CONTEXT、STATUS、IMAGE、PORTS、OWNER（屬於哪個 project 或 pod） | NAME、STATUS | OWNER → IMAGE → PORTS |
  | Images | NAME:TAG、CONTEXT、IN USE、SIZE、CREATED、ID | NAME:TAG、IN USE | ID → CREATED → SIZE |
  | Networks | NAME、CONTEXT、IN USE、DRIVER、SUBNET | NAME、IN USE | SUBNET → DRIVER |
  | Volumes | NAME、CONTEXT、IN USE、DRIVER、MOUNTPOINT | NAME、IN USE | MOUNTPOINT → DRIVER |
  | Contexts | NAME、RUNTIME、STATUS、ADDRESS、SOURCE（自動／手動） | NAME、STATUS | SOURCE → ADDRESS → RUNTIME |

  - CONTEXT 欄只在勾兩個以上時出現，出現了就保留。
  - IN USE 是「幾個 container 在用」，沒人用的那一列變暗，一眼看出哪些可以清（目標 3）。
  - Volumes 不放 SIZE：算大小要掃整個 volume，太慢；放到 [3] 的 info 裡再算。
- [ ] **Contexts 種類**：清單是唯讀的細節（勾選只在 `C` 選單做），勾選中的用 Lavender 標出；Enter 進 info：引擎版本、作業系統、socket 路徑、磁碟用量（`docker system df` 那些數字），連不上時寫原因和解法。

### Monitor

```
 [B]rowse  [M]onitor                                   [C]ontext: orbstack +2
━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━ 1 ━ 2 ━ 3 ━
┏ shop/web-1 ━━━━━━━━━━━━━━━━━━━━━━━━━┓┌ shop/db-1 ──────────────────────────┐
┃ GET /api 200                        ┃│ ready for connections               │
```

- [ ] **Pin**：container 的 Space 選單有 Pin to monitor；Compose、Pods 有 Pin all to monitor（把那一組正在跑的全部 pin）。
- [ ] **整個畫面是 grid**，只顯示正在跑的；container 結束，那一格自動消失，後面的往前補。
  - 當掉時想看最後的 log：回 Browse 看那個 container 的 log 分頁（container 被刪掉之前，runtime 都還留著）。
- [ ] **pin 認 context ＋ 名字**，不認 container ID：compose 重建 container 時 ID 會變，同名的再跑起來就回到原位。
- [ ] **pin 和順序在重開 app 後還在**，每個 context 各記一份。
- [ ] **一頁幾格可以設定，1 到 4**（user 2026-11-26：「我們在 monitor 那邊作一個 panel operation 來設定每一頁要顯示的數量，只能選 1~4」；原本是定死 4 格、不給設定）。最多還是 4 格：1 格佔滿、2 格左右並排、3 格上排 2 下排 1、4 格 2×2。理由：log 一行很長，分三欄每格只剩約 40 欄，會被折斷。
- [ ] **平常（grid）**：
  - `hjkl` 移焦點；在最右欄按 `l` 翻到下一頁第一格，在最左欄按 `h` 回上一頁。
  - ~~`1`–`9` 不作用。~~ 2026-11-26 改：`1`–`9` 直接跳到那一頁（見下面「換頁」）。
  - 每一格都跟著最新的 log，不能捲動。
- [ ] **換頁**（user 2026-11-26，經 terminu session 轉達；取代原本的 Pager mode 與分隔線右邊的頁碼）：
  - Monitor 整個畫面是一個 panel `[1] PINS`，格子畫在裡面（terminu-go 不開「沒有 `[N]` 的 panel」的 API；標題用 PINS 不用 LOGS）。
  - 沒有 Paging mode。`PgUp|PgDn`、`gg|G` 翻頁，就是 panel 平常的捲動。
  - 框的右下角把第幾頁寫成捲動位置：`2 of 3`。
  - 在 PINS 上 `1`–`9` 直接跳到那一頁；只有一頁時不作用；超過九頁時 `1`–`9` 到前九頁，其他用 `PgDn`。
  - 讓人知道有這個鍵：框左下角的 hint 多一對 `1–3:page`，範圍跟著頁數，只有一頁時沒有，超過九頁寫 `1–9:page`；排在 Enter 後面；`?` 也列。
  - 不要：menu 裡的 `[P]age` 列（「不要，這好難用」）；框上畫 `[1] [2] [3]` 的頁碼（框上的 `[N]` 只代表 panel）。
  - 數字鍵要等 terminu-go 開 API（畫面上唯一拿得到 focus 的 panel 可以收數字鍵）。
- [ ] **格子框上不寫 `[N]`**，只寫 container 名稱（例：`shop/web-1`）。
- [ ] **View mode**：在格子上按 `Enter` 進入，才能捲動。
  - 捲動：`j|k` 一行、`u|d` 半頁、`gg|G` 頭尾。
  - 搜尋：`/`，`n|N` 下一個／上一個。
  - 選取：`v` 進入選取模式（模式名 `View>select`），`y` 複製。
  - 離開：`Esc` 一次退一層；離開 View 回到跟著最新的 log。
  - View 期間新的 log 照樣在收，只是畫面不跳。
- [ ] `z` 放大一格，再按一次還原；跟 View mode 互不相干。
- [ ] **Drag mode**：`D` 拿起焦點那一格，`hjkl` 搬動，推到邊再按就跨頁；`Enter` 放下、`Esc` 放回原位。
- [ ] **Space 選單**：
  - **Move to start**：直接丟到第一頁第一格，其他往後退一格。焦點不跟過去，使用者可以連丟好幾個，最後再切到第一頁。
  - **unpin**。
  - **unpin all**（user 2026-11-26：「Monitor 應該要有個 panel operation, clear all pin」；先問一次，user：「Unpin all 先問 ok」）。
- [ ] **沒有 pin 時**：一句說明，告訴使用者到 Browse 的 container 上按 Space → Pin to monitor。

### 操作（Space 選單）

- [ ] **Containers**：start、stop、restart、刪除（先問）、`[S]hell`（照 kbu，在 boxu 裡開終端機）、Pin to monitor、有對外 port 時在瀏覽器打開 `localhost:port`。
- [ ] **Compose**：up、down（先問，另外問要不要連 volume 一起刪）、restart、pull、Pin all to monitor。
  - 靠 container 上的 `com.docker.compose.project.config_files` 和 `com.docker.compose.project.working_dir` label 找回 compose 檔，照著執行 `docker compose`。
  - compose 檔被刪或搬走時，up、pull 做不了，只剩 stop、down 這類不需要 compose 檔的操作。
- [ ] **Pods**：start、stop、restart、刪除（先問）、Pin all to monitor。
- [ ] **Images**：pull（更新）、刪除（先問）、清掉沒有標籤的 image。
- [ ] **Networks**：刪除（只有沒人用的能刪）、清掉全部沒人用的。
- [ ] **Volumes**：刪除（只有沒人用的能刪，先問）、清掉全部沒人用的。
- [ ] **Contexts**：新增、編輯、刪除（只限手動加的）、重新測試連線。
- [ ] **CRI-O 和 containerd 的 `k8s.io` 只能看，不能改**：那些 container 由 kubelet 管，在 boxu 裡 stop 掉，kubelet 會馬上再開一個，反而把狀況搞亂。這兩種 context 只提供 log、info、relatives、進 shell；要改請用 kbu 或 kubectl。

### 調整 panel 大小（要收進 tdp）

- [ ] **鍵只作用在 focus 的 panel**：`>` 變寬、`<` 變窄、`+` 變高、`-` 變矮（`+ -` 借 vim 的 `Ctrl-W + -`；`<` `>` 原本就是 `Ctrl-W < >`）。
- [ ] **移動的是那個 panel 邊上的線**；碰到同一條線的 panel 全部跟著動，另一側的 panel 跟著縮放。
  - 上排 `|1|--2--|`、下排全寬 `|--3--|`：focus 1 按 `>`，只有 1 變寬、2 變窄，3 不動；focus 1 按 `+`，1 和 2 一起變高、3 變矮。
- [ ] **兩邊都有線**時，寬度動右邊、高度動下面；貼著畫面右邊或底部就改動另一邊。
- [ ] **全寬的 panel**（例：[3]）按 `<` `>`，在 footer 提示「這個 panel 已經是全寬」。
- [ ] 任何一個被影響的 panel 縮到最小，線就停。
- [ ] **記憶**：寬度依終端機寬度、高度依終端機高度，記在 `state.yaml`（只有移動過線才寫）；`=` 把目前畫面的線全部回到預設。
- [ ] **Monitor 只記一條直線、一條橫線**，每頁、每種格數共用（1 格沒有線，2 格用直線，3 格用上排的直線加橫線，4 格兩條都用）；`=` 回到正中間。
- 這套規則已經交給 terminu session 寫進 tdp、交 tgo 實作，之後 gittu、ccodu 跟著改。

### 窄終端機

- [ ] 照 tdp：60×32 要能完整使用、所有 panel 並排（L1）；放不下時只畫 focus 的 panel（screen.5）；比最低尺寸小時只畫三列說明（screen.7）。
- [ ] Browse 在 60 欄時：[1] 約 16 欄、[2] 約 44 欄，[3] 全寬；[2] 照上面的「藏欄順序」藏欄位。
- [ ] Monitor 在 60 欄時照樣 2×2（每格約 30 欄，log 會被截斷，細看用 `z`）。

## 技術選擇

- **前端**：TUI，Go 加 terminu-go，照 tdp；用 `/terminu` harness 開發。
- **後端**：沒有伺服器。每個 context 各自連到它的引擎：
  - Docker、Podman：各自的 API client（Podman 讀 pod 要用 libpod API）；ssh 的 context 各開一條 ssh 連線。
  - containerd、CRI-O：gRPC。
  - 需要互動的（進 shell、`docker compose` 指令）呼叫 CLI，加 `--context`；終端機用 terminu-go 的 `Terminal`。
- **資料庫**：不用。
  - `config.yaml`：手動加的 context。
  - `state.yaml`：勾選了哪些 context、Monitor 的 pin 和順序、panel 線的位置。
- **部署**：照家族慣例（Homebrew tap `vulcanshen/tap`、安裝腳本、Scoop）。

## 架構概述

- **Context 層**：偵測與手動設定 → 每個勾選的 context 一條連線 → 各自的事件串流（或定時重讀） → 用引擎 ID 去重 → 合成每個種類的清單。
- **Runtime 轉接層**：四種 runtime 各一層，對外是同一組物件（container、group、image、network、volume）。不支援的種類回報「沒有」，讓畫面決定變暗並說明。
- **Browse**：[1] Kinds → [2] 清單 → [3] info／relatives／log。relatives 由轉接層的對應關係算出（container ↔ network、volume、image、group）。
- **Monitor**：pin 清單（context ＋ 名字，存在 `state.yaml`）→ 跟正在跑的 container 對上 → 分頁的 grid，每格一條 log 串流。
- **操作**：Space 選單 → 轉接層（或 CLI）執行；CRI-O 和 `k8s.io` 只開放唯讀操作。

## 已知代價與待釐清事項

### 代價

- 四種 runtime 要各寫一層轉接，模型也不一樣（compose、pod、namespace），工作量最大。
- containerd、CRI-O 的 socket 預設只有 root 能連，很多人第一次會看到「權限不足」。
- 勾很多 context（尤其 ssh 遠端）時，連線數和事件串流跟著變多。
- Monitor 的格子在 60 欄時每格只有約 30 欄。
- 有兩處跟 tdp 不一樣，要記成 boxu 的偏離：
  - Monitor 格子框上不寫 `[N]`、平常 `1`–`9` 不作用。原因：格子是自動排的、會分頁，編號沒有固定意義。
  - Drag mode 擴展到二維 grid。別的 app 也需要時，再提到 tdp。

### 要實測

- docker-compose 和 podman-compose 在 container 上打的 label 是否相同。
- Mac 上的 containerd、CRI-O 多半跑在虛擬機裡（Colima、Lima、Rancher Desktop），socket 不在本機，可能偵測不到。
- CRI-O 有沒有事件串流可以接。

### 待定（在 boxu session 談）

- [3] info 分頁裡放什麼、什麼順序（每個種類各一份）。
- Browse 上下的預設比例 4:6：user 2026-11-26 看過成品，「Browse 這樣可以」。

## 後續可擴充

- volume 內容瀏覽（透過暫時的 container）。
- 從 image 建立 container。
- `docker cp` 這類檔案進出。

## Brainstorm 筆記

- **Podman 自己算一個 runtime**：一開始我把它算在「Docker API」裡（它有相容 API），但它有 pod，而且同一台機器可能 Docker、Podman 都裝，所以分開。
- **Runtime 改成 Context**：Docker 本身有 context（Docker Desktop、OrbStack、Colima 等各註冊一個，也能 ssh 連遠端），Podman 有 connection，containerd 有 namespace。使用者真正要選的是「連到哪個端點」，runtime 只是屬性。
- **context 從「一次一個」改成「可以複選」**：一開始照 kbu 的 context 一次看一個。後來 [1] 的 Kinds 改成固定清單，混在一起的問題就變小了（每個種類只收有這種東西的 context、同種類欄位一樣、relatives 不跨 context），而且 Monitor 可以同時 pin 不同 runtime 的 container。
- **containerd 的 namespace 不當成群組**：它比 compose 高一層（Docker 的全部東西都在 `moby` 裡，連 image 都分 namespace），當群組會跟 Compose 的層級打架。
- **群組不合併命名**：試過 Groups、Projects、Stacks，user 都不要。compose project 是「一起管理的一組」，pod 是「共用網路、綁在一起跑」，本質不同，所以 Compose、Pods 分成兩個種類，各用本來的名字。
- **否決的版面**：
  - [1] Kinds 跟著 runtime 變：切換時位置和手感都會跑掉。
  - 在 Containers 裡用樹狀分組：標題列和 container 混在一起，欄位對不上，排序篩選不知道排誰。
  - 我提的三 panel（[3] 放 Logs·Relatives·Inspect·Stats 分頁）：user 不要。
  - 只有兩個 panel、鑽到底在 [2] 開分頁：後來 user 嫌 [1] 太浪費。
  - 我提的「Kinds 改成 [2] 上框的分頁」：user 改提現在的三 panel 配置，[1] 只佔上排一小塊，[3] 全寬。
  - 在 project 上做合併 log 的分頁：改成 Monitor。
  - 把 container 叫成「Boxes」：box 只用在 app 名字。
- **Monitor 的演變**：先參考 sshu 的 grid（[1] 連線清單、[2] 排列方式）→ user 拿掉 pinned 清單和 layout，一律 grid、只顯示在跑的 → 加 hide 縮成 badge → pin 太多時改成分頁，拿掉 hide 和 badge → 數字鍵跳頁跟 tdp K1 衝突，改成 boxu 自己的 Pager mode，平常數字鍵不作用 → 頁碼放分隔線右邊。
  - 否決過：最小格子加放不下自動縮 badge、一頁幾個讓使用者設定、不限制一直縮、Move to start 讓焦點跟過去。
- **panel 調整大小**：gittu 的 `<` `>` 調整後記在 `state.yaml`，user 認為要變成家族通用，而且每個 panel 都能調寬調高。
  - 討論過兩種規則：「調整 focus 的 panel」（vim）和「照符號方向移動最近的線」（gittu 現在的做法），user 定了前者，加上「碰到同一條線的 panel 一起動」。
  - 選 `+ -` 是因為 vim 的 `Ctrl-W + -` 跟 `Ctrl-W < >` 是同一組，而且家族 13 個 app 和 tdp 都沒綁。
- **參考過的家族 app**：kbu v4.1.3（Relatives、workload 的 log 合併上色、context 和 namespace 選單、`z` 全螢幕、Alterm）、sshu v3.0.1（grid、畫面 chip 列 `[M]anage [F]ile transfer [S]SH`、新增 host 的表單）、gittu（`<` `>` 與 `state.yaml`）、tetru（Gaming 模式）、ccodu（Clauding 模式）。

- **social preview**（user 2026-11-26）：「我們的 social preview 應該也還沒作，有 social-preivew 的新的 skill 可以用」。

- **平台**（user 2026-11-27）：討論過 Windows 原生版，「那不用，就維持就好」：只出 macOS 與 Linux，Windows 上用 WSL 跑 Linux 版。原因：Windows 原生能用的只有 Docker Desktop（named pipe，還要另外實作）與 ssh 連出去的，受益範圍窄。
