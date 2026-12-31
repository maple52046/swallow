# Server 與 infrastructure

[English](../../../docs/en/guides/servers-and-infrastructure.md) · [文件首頁](../README.md)

Server 是 provisioner machine 的 reconciled projection。User 可以檢視、組織、
保護與操作 Server，但不會建立 Server record。

## 新增 Server

Machine 進入 provisioner 的 inventory 後就會成為 Server。**Servers → Add servers**
（空的 Server 列表也會提供）一次問一個問題，最後只顯示要做的那一步，接著等待並列出
陸續出現的 Server。Site 還沒有 provisioner 時，改為顯示 **Connect a provisioner**。

| 回答 | 要做的事 | 結果 |
| --- | --- | --- |
| 從 PXE 開機，provisioner DHCP | 讓 server 從 PXE 開機（重開機或開機由你決定）。 | 先是 **New**，自動檢視後變成 **Ready**。 |
| 從 PXE 開機，external DHCP | PXE 經由 iPXE Boot ISO：把 server 的 BMC 位址與帳密交給 swallow，由它[掛載 ISO 並開機](#透過-redfish-從-boot-iso-開機)；或自己在 BMC console 掛上畫面上的 Boot ISO URL（Virtual Media，從虛擬光碟開機一次）。 | 同上。 |
| 保留 OS | 在該主機執行畫面上的指令。 | **Deployed**，OS 不變、不重開機。 |

不需要在 MAAS 按 *Commission*：swallow 會等 enlistment 結束並關機後自行檢視（見
[檢查硬體](#檢查硬體)）。

libvirt virtual machine 改由 hypervisor 以名稱納管：見
[libvirt virtual machine](#libvirt-virtual-machine)。若你自己讓它開機進入 enlistment（從網路或
iPXE 開機媒體開機），enlistment 無法替它設定 power driver，MAAS 因此看不到它關機；它的
檢視會停下並提示 **Set power configuration**。替它設定 `virsh` 的
[Power configuration](#power-configuration) 後再 retry。

### 透過 Redfish 從 Boot ISO 開機

在 **Redfish** 分頁一行輸入一個 BMC 位址（最多 32 個），以及它們共用的 BMC 帳密，再按
**Mount and boot**。swallow 會逐台檢查 BMC、掛載 Boot ISO、把開機導向它，然後開機。
通常約需五分鐘，其中大部分是掛載後刻意等待的三分鐘。每個 BMC 各有一列，顯示目前的
步驟與結果，失敗時可以按 **Retry**；一台失敗不影響其他台。

- swallow 只在這次掛載使用這組帳密，不會儲存。關閉 dialog 後要重新輸入。
- 已經開機的 server 不會被更動，並會回報。要重開它，請勾選 **Restart servers that are
  already on**；上面執行中的一切會直接中斷，不會正常關機。
- BMC 屬於既有的 Server 時會被拒絕，請改用該 Server 的
  [Boot Media](os-provisioning.md#沒有-provisioner-dhcp-的網路boot-media)。
- 關閉 dialog 不會停止掛載，再次開啟這一步就能繼續追蹤。重啟 swallow 的 API 服務則會
  中斷它，重新送出即可。
- swallow 必須能以 HTTPS 連到 BMC，BMC 也必須能連到 Boot ISO URL。

Server 納管後，swallow 會認出它、在該列附上連結，並以同一個 Boot ISO 啟用它的 Boot
Media，所以接下來的硬體檢視與每次 OS deployment 都會再從這個 ISO 開機。你可以隨時在該
Server 停用它。之後 swallow 使用 MAAS 持有的 BMC 帳號；如果那個帳號不能使用 Redfish，
檢視會停下並要求處理。

從 BMC console 自行開機的 server，swallow 認不出來：請在檢視重開它之前，按它旁邊的
**Enable Boot Media**。

swallow 連不到 BMC 時，**Swallow cannot reach the BMC?** 會顯示 `curl` 指令：插入 virtual
media、設定下次從它開機一次，並開機；`curl` 會詢問 BMC 密碼。指令假設 system 為 `1`、
virtual media 為 `CD1`，並附上列出實際 ID 的方式。

### 保留 OS

保留 OS 的指令不需要事先安裝任何東西：

```bash
curl -fsSL 'https://swallow.example.com/downloads/swallow-enroll.sh' \
  | sudo sh -s -- --provisioner=maas --endpoint '<MAAS URL>' --token '<MAAS API key>'
```

Script 會從你的 installation 下載 swallow CLI，再執行 `swallow servers enroll`，它包裝
MAAS `maas-run-scripts register-machine` 與 `report-results`。主機需要 `curl`、
`python3`，並能以 HTTP 連到 swallow 與 MAAS（Ubuntu、x86_64）。之後不會自動檢視（檢視
會重新開機）。它一旦是已佈署、未 lock，且 Site 的 automation 能登入，swallow 就會在上面安裝 Node
Exporter，不需要額外步驟就有用量圖表（[Monitoring](monitoring.md#node-exporter-會一直保持安裝)）。指令含有
provisioner 的 API key，這是 MAAS 所需；只在可信任的主機執行，
否則請在 MAAS 更換該 key。

在 swallow 替它部署 OS 之前，這台主機仍屬於安裝它的人。swallow 在上面部署的東西不會動它自己的 package
來源、Python index 與 container registry 設定，即使 Site 使用 [Local repository](dashboard.md#local-repository)
也一樣：每個 artifact 都從其模組宣告的上游來源取得，swallow 只會加入你安裝的軟體所需的第三方 package 來源（例如
安裝 Docker CE 時加入 Docker CE 的 repository）。先前的 deployment 曾把來源指向 Local repository 的主機，下一次有東西
部署在它上面時會拿回自己的來源。swallow 也不會自行在它上面安裝 directory client（SSSD）；你仍可以從 **Software**
安裝。

swallow 中 Server 的位址，是 MAAS 記在主機網卡上的位址，而 MAAS 可能接受了第一次硬體回報卻
沒有記下它。因此指令會確認 MAAS 記下了主機連往 MAAS 時用的位址，沒有就再回報一次；仍然沒有
時會印出警告，並指出要檢查的 MAAS machine。已經加入卻沒有位址的主機，以同一個指令加上
`--system-id <Provider machine ID>` 再執行一次即可補上：它會重新回報硬體，而不是重新註冊。

MAAS 註冊保留 OS 的主機時不會設定 power driver，所以它的 power 按鈕顯示 **NO DRIVER**，swallow
也無法切換。之後替它設定 [Power configuration](#power-configuration)（Server 列表上的
power 按鈕會直接開啟設定），或在 **Add servers** 勾選 **Configure BMC**，
讓指令多帶 `--configure-bmc`。加上它時，主機會經本機的 IPMI interface 在自己的 BMC 上
建立或重用一個 IPMI 使用者，在 MAAS 把 BMC 記成這台 server 的 `ipmi` power driver，並
確認 MAAS 讀得到電源；MAAS 讀不到時會回復原本的 driver。主機上需要 `ipmitool` 與
`/dev/ipmi0`；它不安裝任何套件、不切換電源，也不改 BMC 的網路設定，BMC 沒有 IP 位址時
會拒絕。密碼只從主機交給 MAAS。已經加入的主機，以
`--configure-bmc --system-id <Provider machine ID>` 執行指令。

## libvirt virtual machine

libvirt hypervisor 上的 virtual machine 以 domain 名稱納管，不需要輸入 MAC 位址。
Hypervisor 本身必須是該 Site 中 **Deployed** 的 Server。swallow 以 Deployment Key 透過
SSH 登入它，帳號為它的 Server Default User 或你指定的帳號，該帳號必須能執行
`virsh -c qemu:///system`（Ubuntu 上為 `libvirt` group）。

```bash
swallow servers virtual-machines list hv1                       # domain、狀態、MAC、已對應的 Server
swallow servers virtual-machines enroll hv1 lab-vm-1 lab-vm-2 \
  --integration int1 [--boot-iso iso1] [--account ubuntu] [--power-off-running]
```

Development build 的 Dashboard 在 **Add servers → It is a libvirt virtual machine**
（實驗功能）提供相同流程：選擇 hypervisor、列出它的 virtual machine、勾選要納管的項目，
並可選擇 Boot ISO。

納管會啟動一個 `enroll-virtual-machines` Workflow，每台 virtual machine 一個 Task 並行
執行。每個 Task 會確認 domain 已關機（加上 `--power-off-running` 時由 swallow 關掉執行中
的 domain）、讓 provisioner 的 SSH key 能登入 hypervisor 帳號，並在指定 Boot ISO 時（網路
不由 provisioner 的 DHCP 服務）把 ISO 放到 domain 的 CD-ROM 並設為第一開機裝置。接著以它
的 MAC 位址與 `virsh` power driver 在 MAAS 註冊，且**不執行** commissioning，然後等待
Server 出現。之後由自動檢視透過 MAAS 啟動 virtual machine，並帶到 **Ready**。已經是
Server 的 domain 會沿用，不會重複建立。

| Task 停下的原因 | 修正後 retry 該 Task |
| --- | --- |
| `domain_running` | 先關閉 virtual machine，或加上 `--power-off-running` 重新納管。 |
| `provisioner_cannot_reach_hypervisor` | 讓 MAAS rack 的 SSH key 能登入 hypervisor 帳號（installation 會把它記錄在 provisioner Integration 的 `virshSshPublicKey`，Task 會負責授權）。 |
| `hypervisor_unreachable` | 確認 hypervisor 的 SSH 有回應、接受 Deployment Key，且帳號能使用 libvirt。 |
| `machine_registration_refused` | 依 MAAS 的原因處理，例如 hostname 已被使用。 |
| `server_not_projected` | 確認 provisioner Integration 已啟用且持續同步。 |

不存在的 domain，或架構不是 `x86_64`、`aarch64` 的 domain，會直接失敗、無法 retry。

## Inventory 與 detail

Servers list 支援 Site scope、pagination、search、status／capability filter、
可分享且由 URL 擁有的 view、live row update 與 bulk selection。Server detail workspace 將 summary、
activity、monitoring、network、storage 與 PCI observations 分開。swallow 安裝過 Docker CE
的 Server 另有 **Containers** tab，管理該 host 的 Docker images、containers、volumes 與
networks（見 [Managed Software](managed-software.md#docker-engine-api-與-containers-tab)）。

Link 與 automation 一律使用 opaque Server ID。不同 Site 擁有相同 hostname 或
address 是合法狀況。

### Filter view 與 display preference

Inventory 上方的 chip 是內建 operational view：**All**、**Deployable**、
**Active deployments** 與 **Needs attention**。**Filters** 可再設定 provisioning、
health、membership、GPU、hardware、placement、tag、lock、provisioner sync 與 absent
Server facet。明確選擇 provisioning state 時會離開內建 view，避免兩者形成不明顯的衝突。

Provisioner 尚未符合 swallow 期望的 Server，會在名稱下方顯示 **Provisioner sync**
狀態，例如 **Drift detected** 或 **Needs attention**；focus 或 hover 可看說明。已同步的
Server 不顯示任何標記。**Provisioner sync** filter 可只列出尚未同步、需要處理、發生
drift、仍在套用或被 hold 的 Server。

Search、view、filter、grouping、sort、direction、Site scope 與 page 都編碼在 URL；
複製或加入書籤即可重新套用相同 view，沒有另一筆有名稱的 saved-view record。
**Display** 的 density 與 page size 是 browser-local preference，因此不會隨分享的 URL
傳遞。Filter set 改變時 selection 會清除，且永遠不會存進 link。

### GPU inventory

Server Summary 的 **Capacity** card 會區分 **Compute GPUs** 與 **Display GPUs**。
Compute GPU 是 workload accelerator，會計入 fleet capacity，包含辨識出的實體
accelerator 與 passthrough virtual function。Display GPU 是 local-console、BMC 或
virtual-machine console controller，例如 ASPEED、Matrox G200 與 virtio-gpu。它們仍
保留在 hardware inventory 中，但不會膨脹 accelerator capacity，也不會讓 Server
因此變成 GPU-eligible。

Inventory 的 **Hardware** 欄位以 icon 加上簡短資訊顯示 CPU、RAM 與 compute GPU：
廠牌與核心數、記憶體容量、GPU 廠牌與數量；hover 或 focus 一個項目可看 provider 回報的
完整 CPU model 或 GPU model。**GPU** filter 與 GPU vendor、model facet 只計算 compute
GPU，所以只有 display controller 的 Server 不算有 GPU。

此分類會保留 provisioner 的完整 observation，同時避免把 console controller 當成
workload device。Provider 回報但無法辨識的 GPU 預設為 compute，避免真正的 accelerator
被無聲略過。Canonical 定義請見
[GPU Inventory](../../development/glossaries/terms/gpu-inventory.md)。

## 判讀 Deployment 欄位

**Deployment** 欄位顯示 Server 的 OS deployment state；mobile Server card 與
Server detail header 也使用相同呈現。它會依下列順序合併最新的 swallow deployment
result 與 provider-neutral
[`provisioning.state`](../../development/glossaries/terms/os-provisioning-state.md)：

1. 正在執行、但不是 OS 安裝的 provider 工作：**Releasing**、**Inspecting**
   或 **Testing**。
2. 正在執行或未成功的 swallow deployment：**Deploying**、**Verifying**、
   **Failed**、**Attention** 或 **Canceled**。
3. 已安裝 OS 時，以純文字顯示 image 名稱。
4. 其他情況依 OS provisioning state 本身的名稱顯示。

Server detail header 不顯示 image 名稱，而是顯示結果：swallow 佈署並驗證過的 OS
顯示 **Deployed**；OS 已安裝但沒有 swallow deployment result 時顯示 **Unknown**。
已安裝的 image 請見 Summary card。

| 顯示 | User 應如何判讀 |
| --- | --- |
| Inspecting / Testing | Provider 正在盤點硬體，或執行硬體測試。 |
| Releasing | Provider 正在讓 Server 回到 available pool，包括執行要求的 disk erase。 |
| Deploying / Verifying | Provider 正在安裝 OS，或 swallow 正在驗證安裝結果。 |
| Ready | Server 位於 provider 的 available pool，可以接受 OS deployment；此狀態取代舊的「Not deployed」標籤。 |
| Allocated / New / Retired | Server 已保留但尚未佈署、尚未完成硬體 inspection，或已退出服務。 |
| Failed / Broken / Rescue | 上一個 lifecycle action 失敗、provider 將 machine 標為不可用，或 Server 位於診斷環境。 |
| Unknown | 目前沒有 provider observation，或 adapter 無法辨識 provider state；不代表 Ready。 |

進行中的狀態會在標籤後顯示小型 spinner。文字本身才是 state，spinner 只提供
視覺提示。整列或 mobile card 也會呈現淡藍色底色，並有柔和光帶掃過。將滑鼠
停在 state 上，可查看 provider failure reason 等細節。

起始時間已知時，list row 與 mobile card 會在 state 下方顯示 timer icon 與持續
更新的執行時間；Server detail header 則顯示在 state 旁。swallow OS deployment
從 deployment 開始時起算，從 **Deploying** 進入 **Verifying** 時不會重設。
Provider 工作（**Releasing**、**Inspecting**、**Testing**，或不是由 swallow
發起的 **Deploying**）則從 swallow 第一次觀察到該 state 時起算。將滑鼠停在
執行時間上可查看起算依據。

Provider state 的起始時間是 swallow 的 observation，不是 provider 確切的
transition time；其精確度約等於 inventory reconcile 或 targeted Server refresh
的頻率。Release 等 user action 後，list 會持續追蹤該 Server，因此時間會接近
即時。起始時間未知時不會顯示執行時間。

Release 接受後可留在 list：provider 執行期間該列會變成 **Releasing**，Server
回到 pool 後再變成 **Ready**。Release 或 Recover 的成功通知會提供 **View workflow**，
連到執行它的 Workflow。

仍被執行中 Workflow 佔用的 Server 無法 release。Release 對話框會列出這些工作；勾選
**Cancel blocking Workflows** 會由 swallow 取消它們。Release 會立刻被
接受，等被取消的工作結束後自動開始，可能需要幾分鐘；被取消的 OS 部署可能已先把 Server
收回 **Ready**。Failed Server 上的 **Cancel and recover** 也是同樣的做法。

在 Server detail 頁，**Releasing** 的 Server 會顯示一個 banner，連到正在追蹤這次
release 的 Workflow（Release、Recover，或會 release Server 的 Platform uninstall）。
若該 Workflow 需要處理，或在 provider 仍在 release 時已結束，banner 會說明並另外連到
**Provider events**。若沒有 Workflow 涵蓋這次 release（由 provisioner 端發起），banner
只連到 **Provider events**。Provider 正在 release 的 Server，swallow 無法變更其狀態：
Release、Recover、Lock 與 Deploy OS 會維持不可用，直到 provider 讓它回到 **Ready**
或回報失敗。

### 下一步圖示與 Actions 選單

狀態需要下一步時，Deployment 欄的狀態後方會出現一個小圖示。圖示沒有文字：將滑鼠
停在圖示上或以鍵盤 focus，即可看到它的用途；連到 Activity 的圖示也會標出會開啟
Server **Activity** 分頁的哪個區塊。由上往下第一個符合的條件生效。

| 圖示 | 條件 | 開啟 |
| --- | --- | --- |
| 警示 — **Review activity** | Server 已不在 provider inventory 中（absent）。 | **Activity → Provider events** |
| 火箭 — **Deploy OS** | Server 未 lock 且為 **Ready**。 | 不離頁的 Deploy OS dialog；固定該 Server，並在 OS image、Installation 與 Networking steps 前檢查 live readiness 與 networking |
| 箭頭 — **View workflow** | swallow deployment 正在執行。 | 該 deployment 的 Workflow |
| 眼睛 — **View activity** | 只有 provider 工作正在執行。 | Releasing 與 Inspecting 開啟 **Activity → Related Operations**，其他開啟 **Provider events** |
| 箭頭 — **View workflow** | 上一次 swallow deployment 失敗或需要處理。 | 該 deployment 的 Workflow |
| 警示 — **Review activity** | Provider 回報 **Failed**、**Broken** 或 **Rescue**。 | **Activity → Provider events** |

閒置的 Server 沒有圖示，請從名稱開啟。Provider 操作（電源、硬體檢查、lock、
recovery、release 與 delete）都在該列的 **Actions** 選單；mobile card 上也是同一個按鈕。

Bulk **Deploy OS** 會在相同 dialog 中固定目前 selection。單台或 bulk deployment
成功後，list／detail 仍留在原頁並持續追蹤各 target 的 projection；bulk selection
會清除，成功通知則提供 **View workflow**。

## Quick view 與 fleet signal

- **All** 顯示目前 inventory。
- **Deployable** 顯示目前存在、未 lock 且為 `ready` 的 Server。
- **Active deployments** 包含 `inspecting`、`deploying`、`releasing`、
  `testing` 的 provider 工作，以及正在 deploying 或 verifying 的 swallow
  deployment。
- **Needs attention** 包含 provider 的 `failed`、`broken`、`rescue`，以及
  failed 或 requires attention 的 swallow deployment。

Fleet overview 的 **OS deployment → Active / Attention** count、預設 operational
sort 與 row highlight 都使用相同規則。正在執行的工作會排在最前面，其次是需要
處理的狀況。

## 檢查硬體

硬體檢視以 `inspect-hardware` Workflow 執行。network boot 剛納管的 Server 會自動
開始，也可以從 **Take action → Hardware checks → Inspect hardware** 手動要求；MAAS
將此動作稱為 *Commission*。執行期間 Deployment state 是 **Inspecting**。Server detail
Summary card 的 **Inspection** 欄位仍會顯示 provider 上次的結果標籤，例如 *Passed*。

Workflow 先等 enrollment 結束（MAAS 會把 machine 關機），若 Server 已啟用 Boot Media
就先套用，再進行最多三次檢視。單次檢視若 15 分鐘沒有 provider 進度就會 abort，
從未檢視過的 MAAS machine 會因此回到 **New**。次數用完後 Workflow 會要求處理：
Server 列表與 Server detail 會顯示 **Hardware inspection needs attention**，並連到記錄原因的 Workflow。
swallow 不會把 Server 標成 failed。

處理方式依停下的原因而定：

| 原因 | 先修正，再 retry |
| --- | --- |
| Enrollment 已結束，但 Server 沒有 MAAS 讀得到的 power driver（VM 的常見情況） | 設定它的 [Power configuration](#power-configuration)；確認 **Power state** 讀得到；若仍開機就關機。 |
| Enrollment 20 分鐘內沒有結束 | 確認主機已完成 enlistment，且 MAAS 讀得到它的電源。 |
| Server 從未以網路開機進入檢視 | 若其網路不是由 provisioner 的 DHCP 提供，請啟用 Boot Media；VM 則把 NIC 或 iPXE 開機媒體排在 hypervisor 開機順序的第一位。 |
| Provider 回報檢視失敗 | 到 MAAS 查看檢視結果。 |

Retry 該 Workflow 的 Task，或重新選擇 **Inspect hardware**；兩者都會重跑整個檢視。
Retry 會再次等待 enrollment 結束，因此不會 commission 一台仍在 enlist 的 machine；
MAAS 讀到 machine 已關機後，大約 30 秒內就會通過等待。Server 沒有等待中的 Workflow
時，**Inspect hardware** 會建立一個略過等待的 Workflow，因為你已確認 Server 現在可以開機。

自動檢視只套用在 swallow 於最近 24 小時內第一次看到、且從未被 swallow 檢視過的
Server。可在 Integration 設定頁的 Connection 分頁以 **Inspect after enrollment**
逐一關閉；手動 Inspect hardware 仍可使用。Server 為 deployed、allocated、rescue，
或正在進行其他 provider 工作或其他 Workflow 時，Inspect 會被拒絕。

## Power configuration

Server 的 power configuration 是 MAAS 用來切換與讀取它電源的 power driver 及其設定。
它由 MAAS 擁有；swallow 即時讀取，並把你的修改寫回 MAAS。設定位於 Server detail 的
**Summary**：有 BMC 的 Server 在 **Management controller** 卡片，沒有 BMC 的 Server 在
**Power control** 卡片。選擇 **Edit power configuration**（或 **Set power configuration**）。

Server 列表上的 power 按鈕也會用到它。沒有 power driver 的 Server 會顯示 **NO DRIVER**
（由人工開關電源的顯示 **MANUAL**），而不是 power state，按下後直接開啟同一份表單；儲存成功後
dialog 關閉，按鈕也會跟著更新。MAAS 讀不到 driver 的
Server（power state 為 **Unknown** 或 **Error**）會在開關機上方顯示警告，並提供
**Edit power configuration**。

| Driver | 適用 | 設定 |
| --- | --- | --- |
| IPMI、Redfish | 實體 Server 的 BMC | BMC 位址、帳號、密碼 |
| virsh | libvirt virtual machine | Hypervisor URI `qemu+ssh://user@host/system`、domain 名稱或 UUID、密碼（選填） |

BMC driver 讓 Server 有 Redfish Boot Media；不論 MAAS 用這兩種 driver 的哪一種，都是對
BMC 探測。URI 指向 swallow Server 的 `virsh` driver，則讓 Server 經由該 hypervisor 取得
libvirt Boot Media（見 [Boot Media](os-provisioning.md#沒有-provisioner-dhcp-的網路boot-media)）。
密碼只寫不讀：留空即保留原密碼（更換 driver 時，除非輸入新密碼，否則會移除）。
密碼欄位的眼睛按鈕可以顯示你輸入的內容，儲存前可以先確認。

使用 `virsh` driver 時，連到 hypervisor 的是 MAAS 而不是 swallow，因此 MAAS rack
controller 必須先能以 SSH 連到 hypervisor 帳號，driver 才會生效。Production 安裝會替同機
的 MAAS rack 建立 SSH key，並在第一次連線時接受新 hypervisor 的 host key；
[納管 virtual machine](#libvirt-virtual-machine) 時會把該 key 授權到 hypervisor。其他情況下，
MAAS 以 snap 安裝時，把金鑰、`known_hosts` 與 SSH 選項放在
`/var/snap/maas/current/root/.ssh`，並在 snap 內確認：
`sudo snap run --shell maas -c 'virsh -c qemu+ssh://user@host/system list --all'`。
URI 保持乾淨：MAAS 不接受 `?keyfile=` 之類的 query 參數。同一台 hypervisor 上的多台
VM 共用同一個 URI，以 domain 區分。

儲存時會先驗證設定：MAAS 會用這些設定讀一次 Server 的電源，最多 20 秒。只有讀到 on 或
off 才會儲存，確認訊息會顯示讀到的狀態。否則（位址、帳號或密碼錯誤，或 MAAS 連不到該位址；
有些 BMC 對錯誤密碼完全不回應，所以會等滿 20 秒）什麼都不會改變：dialog 保持開啟，顯示原因
並保留你輸入的內容，讓你修正。
儲存不會切換電源，也不會恢復檢視；之後再 retry 檢視。屬於 MAAS VM host 的 virtual machine
由 VM host 提供電源，在這裡為唯讀。

## Provider 與 observation failure

Provider error 不會刪除最後一次 projection。UI 會將 provider failure、
observation age 與 health 分開呈現。單台 Server 需要立即更新時使用 refresh；
reconcile 仍是 fleet mechanism。

## Tag

Tag 可編輯單台 Server，也可用 tri-state bulk change。Server 的手動 tag 由 swallow 擁有並套用到 MAAS；
直接在 MAAS 改的 tag 會在下一次定期檢查時改回。Provisioner 不支援 tag 時，Server 上會回報這件事，
swallow 不另存一份。

Automatic tag 是 MAAS 自己套上的 tag，編輯器與 tag 管理畫面會標示 **Automatic**。它包括帶 definition 的
tag（例如可能用來產生 `amd-gpu` 的那種），以及 MAAS commissioning 為每台非實體機維護的 `virtual`。
swallow 會顯示它們，但從不加上；MAAS 再加回來時，swallow 也不當成 drift。你仍然可以在 **Edit tags**
取消勾選 `virtual`，把它從 Server 上拿掉：MAAS 會立即移除，但下次 inspect 這台機器時可能再加回來。
帶 definition 的 tag 不能從個別 Server 拿掉，因為 MAAS 會再套上，只能刪除整個 tag。

Servers 頁的 **Manage tags** 列出 Site 知道的每個 tag、有幾台 Server 帶著它，以及它是否為 automatic：

- **Rename** 手動 tag，會改掉 Site 所有 Server 與 MAAS 上的名稱。改成已存在的 tag 會在確認後合併兩者。
- **Delete** tag，會把它從 Site 所有 Server 與 MAAS 移除，確認框會說明有幾台 Server 帶著它。刪除帶
  definition 的 tag 會一併刪除 definition。Tag 可能決定監控與自動化的目標，刪除或改名前請先確認哪些
  Server 在使用。
- 要一次刪除多個 tag，勾選它們（或 **Select all tags**）後選 **Delete N tags**。確認框會逐一列出每個 tag
  刪除後的影響。這些 tag 會依序刪除；其中一個刪不掉時，其餘照常進行，刪不掉的會保持勾選並顯示原因，
  方便再試一次。

## Zone 與 Pool

Zone 與 Pool 是 swallow 擁有的 Server 分組，只有 admin 能把 Server 放進去。要設定多台 Server 的 Pool，在 Server 列表
勾選它們後選 **Set pool**，每台都保留原本的 Zone。要在列表上設定一台 Server 的 Pool，按它 Pool 旁的鉛筆按鈕。
要設定一台 Server 的 Zone 與 Pool，使用它 **Placement and labels**
卡片上的 **Set zone and pool**，或頁面上的 **Edit → Set zone / pool**。Server 列表的 **Pool** 欄位、篩選、分組與排序都是
swallow 的 Pool；provisioner 的 resource pool 只出現在 Server 的詳細資訊中。

屬於某個 Platform 的 Server 只隨整個 Platform 換 Pool：它的鉛筆按鈕停用，**Set pool** 會列出它並保留原狀，它自己的
**Set zone and pool** 只能改 Zone。請改為搬動 Platform（見 [Platform](platforms.md#platform-runtime-workspace)）。

- **Zone** 屬於一個 Site，在 **Infrastructure → Zones** 管理。Provisioner 有能力時會實現它（MAAS 的 physical zone），
  swallow 會把 machine 搬進去；不支援時 Server 上會回報這件事，swallow 不另存一份。
- **Pool** 和使用者帳號一樣屬於整個 installation，所以一個 Pool 可以有不同 Site 的 Server。admin 在 **Pools** 建立、
  改名與刪除 Pool。Pool 只存在於 swallow：建立 Pool 或把 Server 放進去都不會改變 MAAS，machine 所在的 MAAS resource
  pool 只在 Server 上顯示供參考。新發現的 Server 不在任何 Pool，直到 admin 把它放進 Pool。

Pool 也決定誰可以使用它的 Server。它的 member 看得到這些 Server（以及上面的 Platform、Workflow 與 Validation Run），並以
自己的 SSH key 登入；它的 owner 可以操作它們。在 **Pools** 中點選 Pool 的名稱開啟它的頁面，在那裡管理成員與 sudo
預設值；owner 與 admin 在 Pool 那一列也有 **Add member**。只有 admin 能在 Pool 之間移動 Server，而且一個 Platform 的
Server 只在 admin 搬動整個 Platform 時一起移動。刪除 Pool 會一併刪除它的成員資格；還有 Server 在 Pool 中時拒絕刪除。

升級到 Pool 改為 installation 層級的 release 時，每個 Site 名為 `default` 的 Pool 會合併成一個，其他 Pool 連同成員一起
刪除；有這樣的 Pool 時，升級會先要求確認已備份。之後重新建立需要的 Pool，並把 Server 重新放進去。

## Lock 與 destructive action

Lock 會排除 Server 的自動或 destructive management。解除前先確認沒有 Workflow
或 external user 依賴這項保護。Power、release、delete、rescue/recovery 與
placement action 也受 provider capability 與 current state 限制。

刪除 Server 是 provider-backed action：先刪除 backing machine，再刪除 projection，
避免下一輪 reconcile 立刻重建。

部署過 Platform 的 Server 會一直歸屬於該 Platform，直到該 Platform uninstall 或其紀錄被刪除。
在這之前，**Take action** 會說明它屬於哪個 Platform，並停用 **Release** 與 **Delete only**；
要 release 這些 Server，請 uninstall 該 Platform 並選 **Release all Servers**。

要一次刪除多台 Server，先勾選它們，再從 **Take action** 選 **Delete only**。對話框會
列出所有目標，並標出屬於某個 Platform 或仍被執行中 Workflow 佔用的 Server；刪除不會
uninstall 該 Platform，也不會取消那些工作。輸入要刪除的台數即可確認。若 provisioner
拒絕其中幾台，其他仍會繼續刪除，結果明細會列出每一台被拒絕的原因。

## CLI 範例

```bash
swallow servers list --site-id site1 --provisioning-state deployed
swallow servers list --site-id site1 --provisioning-state inspecting
swallow servers get server1
swallow servers inspect server1
swallow servers power-configuration get server1
swallow servers power-configuration set server1 --driver virsh \
  --address qemu+ssh://maas@hypervisor.lab/system --power-id vm-01
swallow servers power-state server1
swallow servers virtual-machines list hv1        # 已 deploy 的 hypervisor 上的 libvirt domain
swallow servers virtual-machines enroll hv1 vm-01 vm-02 --integration int1
swallow integrations enroll-bundle int1          # existing OS 指令（含 MAAS API key）
swallow provisioning tags edit --server server1 --add rack-a
swallow provisioning tags delete legacy --site-id site1
swallow provisioning tags rename rack_a rack-a --site-id site1
swallow infrastructure zones list --site-id site1
```

精確 flags 請執行 `swallow servers --help`、`swallow provisioning tags --help`
與 `swallow infrastructure --help`。
