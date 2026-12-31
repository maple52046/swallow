# OS provisioning

[English](../../../docs/en/guides/os-provisioning.md) · [文件首頁](../README.md)

OS provisioning 會透過 durable Workflow 改變 provider-owned machine state。
Deployment request 先記錄 intent，再由 provisioner 與 automation stages 將 Server
converge 到 requested result。

## 準備 image

每個 user 都能開啟 **OS Images**，查看 image 與它們支援的 deploy mode，並佈署到自己是 owner 的 Pool 的 Server。
準備 image 是 admin 的工作：在 **OS Images**（側邊欄 **Infrastructure** 的上一項）：

1. 選擇 Site／provisioner catalog。
2. 使用既有 provider image，或 upload supported custom image。
3. 若為 custom image，設定它的 default user（其 cloud-init 建立的帳號；synced 的 Ubuntu、CentOS、
   RHEL image 已有內建值）。swallow 會以此帳號登入已佈署的 Server，見
   [SSH key 與 image 登入帳號](ssh-keys.md)。
4. 佈署前 verify image。
5. 檢查 verification failure 與 target compatibility。

從 Dashboard 上傳 image 仍在開發中，release build 會隱藏 Upload，見
[開發中的功能](dashboard.md#開發中的功能)。

上傳非 Ubuntu 的 image 時，要宣告它的 **base OS**（CLI 用 `--base-image`），例如 Rocky Linux
或 RHEL 10 的 image 用 `rhel/10`。沒有宣告時，MAAS 會把 image 當成 Ubuntu 安裝，deployment 會失敗。
Image 詳細資料會顯示 provisioner 記錄的 base OS；要修改，就重新上傳 image。

Upload limit、content type 與 provider requirement 定義於
[active provisioning contract](../../../api-server/docs/development/api-contracts/api-server/provisioning.md)。
刪除 image 時會從 owning provider 移除它，並一併刪除 swallow 為它保存的 metadata。

## Deployment template

Deployment Template 保存可重用的 user choice，不是 executable automation。
它可以預選 image 與 settings，但 deployment request 仍會驗證每個 current target。
Template 絕不繞過目前 eligibility。

template 位於側邊欄 **Servers** 收合群組下、標示為 **Template** 的 **Deployment Templates** 頁面。
頁面不是 deployment 入口，而是依 Pool 分組的兩欄 recipe card catalog（mobile 為單欄）。Search 會比對
recipe、effective image、Pool、Integration 與使用它的 Platform；展開 **Technical details** 可查看 source id、
完整 network／hardware facts、image architecture，以及相關 Platform 的連結。

建立或編輯分成 **Template & image** 與 **Deployment settings** 兩步。Cloud-init 是 write-only：建立時可加入，
既有值只會顯示 Configured 或 Not configured，且必須透過獨立確認流程 Replace 或 Remove；一般 metadata save
不會讀回 secret。每個 template 屬於建立時選定的 Pool，並記下建立者。
Pool 的 member 看得到並能用它部署，owner 能建立、修改與刪除 Pool 的 template，只有 admin 能把 template 移到別的
Pool；admin 看得到全部 template。建立者離開 Pool 時 template 仍屬於該 Pool。Platform 為節點群組產生的 template 屬於
Platform 的 Pool，在 Pool 裡的 Platform 只使用該 Pool 的 template。template 可以設定最低硬體：CPU 核心數、
記憶體、儲存、GPU 型號與 compute GPU 數，每一項都可以不填。Server 要加入從這個 template 裝機的 Platform 節點群組，必須
達到每一項設定的值，inventory 沒有回報某一項時視為未達；單台部署 OS 不讀它。頁面列出從每個 template 裝機的 Platform
節點群組，使用中的 template 不能刪除。修改 template 只影響之後加入的節點，不會重裝已裝好的節點（見
[節點群組與 partition](platforms.md#節點群組與-partition)）。

## 佈署 OS

請從最接近操作意圖的入口開始：

- Server detail 或 Server row 的 **Deploy OS** 會開啟不離頁的 dialog，並固定該
  Server。Bulk action 會固定 list 上已選的 Servers；若要增減 target，請先關閉
  dialog 並回到 list 調整 selection。
- OS image 的 **Deploy** 會固定該 image，並從選擇 Servers 開始。
- Platform deployment 只有在選取的 Servers 仍需安裝 OS 時，才會重用相同的 image、
  deploy mode、cloud-init、addressing 與 network-assignment controls。Kubernetes 會在
  runtime networking 之前顯示為 **Operating system**；Slurm 則顯示為
  **Server preparation**，且不包含 Kubernetes network fields。

情境 dialog 完成後會留在來源頁。固定 Server 的 dialog 會先執行 live deployment
preflight 與 network inspection，成功後才顯示第一個設定 step；失敗時會逐台列出
問題並提供 Networking 連結，修正後可選 **Check again**。固定 Server 的設定流程是
**OS image**、**Installation**、**Networking**，最後進入 **Review**。固定 image 的入口
則是 **Targets**、**Installation**、**Networking**、**Review**：來源 action 已經固定
catalog image，因此 dialog 完全省略 OS image selection step，只在 dialog 語境與 Review
確認該 image。Target selector 只以可搜尋的 responsive cards 顯示該 provisioner 下 ready
且 unlocked 的 Servers；不符合條件的 Server 不會以 disabled row 出現。所有情境 dialog
都不會在設定 steps 重複顯示 Site、provisioner 與 target 數量，這些資訊集中在 Review。
固定 Server dialog 與 Platform wizard 共用同一個 **OS image** surface：**Refresh** 與標題固定在同一行並左右分開，後面直接呈現說明、OS families 與
images。Configuration source 只在支援 template 的入口出現，不會再包住或重複標示
picker。**Installation** 與 **Networking** 使用相同層級：description 直接位於
標題分隔線下方，接著就是操作欄位，不插入中間 section card。既有
template 請從 Platform flow 選擇；情境 deployment 仍可在 Review 儲存為新
template。送出後 Server 頁會持續追蹤 targets，所有情境成功通知也提供
**View workflow**。Image 選擇會先以 OS family
縮小 catalog，再於該 family 內搜尋與比較 images。Image card 顯示 name、architecture、
size、與 name 不同時的 provider ID、排序後的 tags，以及只用圖示表達的 Disk／RAM
可部署性：勾號表示可以部署，叉號表示不可部署。Custom image 的 failed 與尚未測試
刻意使用相同的不可部署圖示，因為兩者不影響此處的選擇判斷；若 picker 開啟時有
verification 正在執行，則顯示 spinner。這個狀態只讀取一次，不會輪詢。
Provider release 不作為 user-facing label，因此不顯示。Picker 與 page／dialog 共用
同一個 scroll surface，不會再建立內層 scrollbar。Catalog 只會在 step 開啟時載入，
之後僅在選擇 **Refresh** 時更新；refresh 期間仍會保留
既有結果、family、搜尋文字與已選 image。Deploy mode 與 addressing 選項以
完整 choice card 說明影響，其中 memory-backed 選項標示為 **RAM deploy**。Image 只有一種
deploy mode 可用時會預選該 mode；兩種都可用或兩種都不可用時則預選 RAM。User 後續
手動選擇其他 mode 時不會被自動覆寫。選到不可用的 mode 時會顯示 warning，但這個
Dashboard 版本不會因此阻擋下一步或送出。每台 Server 的 network assignment 在寬螢幕使用
比較表格，mobile 則使用有明確 label 的卡片。

每個 Site 必須恰好有一個 enabled provisioner Integration。沒有 provisioner、
有多個、唯一的 provisioner 已停用，或固定 Server／image 屬於其他 Integration
時，deployment 都會被阻擋。請從訊息中的 **Manage integrations** 修正設定；
設定無效期間不會讀取 image catalog，也不會送出 deployment。

Dashboard provisioning flow 會驗證：

- 選擇的 Servers 屬於目標 Site 且可 deploy。
- Image 可用，且對 target 已完成 verification。
- Requested disk／RAM deploy target 受支援。
- Network settings 與 release options 有效。
- 沒有 lock 或 active conflicting Workflow 阻擋 Server。

送出後會為 targets 建立 durable Workflow。請到 **Activity → Workflows** 追蹤；request
成功回傳不代表作業已完成。Server 佈署期間，其詳細頁會顯示 provisioner 目前的安裝階段（例如
*Configuring OS*）。若該階段 25 分鐘沒有推進，Workflow step 會要求處理，而不是等到兩小時上限；
provider 端的佈署仍保持執行，供你檢查、retry 或 release。

## 時間同步

swallow 主機在 UDP 123 提供 NTP，swallow provision 的每台 Server 都使用它。每次 OS 佈署都會在
SSH 就緒後為每台 Server 加入一個 **Configure time synchronization** step；Platform 佈署所
provision 的每台 Server 也一樣。這個 step 會把 OS 已有的時間 client 指向 swallow 主機：有
`systemd-timesyncd` 就用它，否則用 `chrony`，再否則用 `ntpd`；OS 完全沒有 client 時才安裝 chrony，
並停用其他 client。step 的輸出會寫出用了哪個 client。client 兩分鐘內沒有收到回應就會失敗。失敗時請確認
UDP 123 能到達 swallow 主機，再 retry 該 step。
這個 step 以 Ansible 執行，所以 Site automation 必須啟用，否則佈署會被拒絕。

swallow 主機預設跟隨 `ntp.ubuntu.com`。管理員可以在主機上更改這個上游；無論如何，Server 都繼續
跟隨 swallow 主機。

Platform 佈署不會更改時間設定。它在安裝 platform 前會檢查每個節點的時鐘，見
[時鐘檢查](platforms.md#時鐘檢查)。在這個 step 出現前就已佈署的 Server，在重新佈署前保留其 image
自己的時間設定。

## Node Exporter

每次 OS 佈署也會在時間同步之後，於每台佈署的 Server 上安裝 [Node Exporter](managed-software.md#node-exporter)，
讓 Server 上線後就有用量圖表（[Monitoring](monitoring.md)）；Platform 佈署所 provision 的每台 Server
也一樣，除非該 Platform 的 exporters 由 Kubernetes 擁有。Server 的 Software 清單會把它列為已安裝的
Managed Software。安裝失敗不影響 OS：Server 仍是 deployed，但 Workflow 會等待處理，直到你 retry
**Install Node Exporter** step（例如在 RHEL 家族的 image 啟用 EPEL 之後），或取消它，之後 swallow 會
自己再安裝。從那之後 swallow 會讓 Server 一直保有 Node Exporter
（[Monitoring](monitoring.md#node-exporter-會一直保持安裝)）。Release 或 Recover Server 會清除它的
Software Assignment，因為軟體隨 OS 一起消失。

## 沒有 provisioner DHCP 的網路：Boot Media

有些 Server 所在網路的 DHCP 由現場提供、而不是 provisioner，因此無法 PXE 開機進入 provisioner。
對這類 Server，BMC 會以 virtual media 掛載 swallow 建置的
[Boot ISO](../../development/glossaries/terms/boot-iso.md) 並優先開機。ISO 先從
現場 DHCP 取得位址（或使用在 Server console 輸入的靜態位址），再 chain 到該 Server 的
provisioner。

libvirt virtual machine 沒有 BMC。當它的 `virsh` power configuration 指向一台 swallow
Server 作為 hypervisor 時，Boot Media 改由該 hypervisor 處理：swallow 把 Boot ISO 上傳到
hypervisor 的 `default` storage pool（hypervisor 沒有這個 pool 時會建立）、放到 domain 的
CD-ROM（需要時新增 CD-ROM），並在 domain 定義中把 CD-ROM 設為第一開機裝置。它不需要 Boot
Media base URL、幾秒內完成，並持續到停用為止。Server Summary 會在 **Power control** 卡片中
顯示它，並提供 **Re-detect hypervisor** 與 **Check hypervisor**；在 Dashboard 中這是
development build 的實驗功能，CLI 與 API 則在每個 release 都提供。
[納管 virtual machine](servers-and-infrastructure.md#libvirt-virtual-machine) 時指定 Boot ISO
會自動完成這些設定。

- **只在需要這條路徑時建置：** 開啟 **Infrastructure → Boot ISOs → Build Boot
  ISO**。只有一個 provisioner Integration 時，Dialog 會顯示 read-only summary；
  有多個時才需要先選 Integration。**MAAS rack address** 會從 Integration endpoint
  建議，只保留 hostname 或 IPv4，去除 region API 的 scheme、port 與 path。你可以將
  建議值改成 Site DHCP 網路實際能連到的位址。Dialog 會在 **Advanced settings**
  自動產生 `<integration-name>-ipxe`，並預覽
  `http://<rack>:<port>/ipxe.cfg`（預設 port `5248`），這是 BIOS 的 chain；UEFI 會
  從同一個 rack 與 port 載入 `grub/grub.cfg-<mac>`。請自行確認 rack 位址；
  swallow 不會解析或連線測試。
- **固定開機流程：** swallow 使用固定的 template render script，不提供 script
  編輯。它從現場網路取得 DHCP、將 rack 設為 `next-server`，不使用 DHCP boot
  filename，接著由韌體決定開機程式：BIOS 執行 iPXE，chain 到 rack 的 `ipxe.cfg`；
  UEFI 執行 ISO 內建的 GRUB，自行取得 DHCP 租約後載入 rack 的
  `grub/grub.cfg-<mac>`，也就是 MAAS 原生的 UEFI 路徑，接著載入 MAAS 的 default 設定，
  讓 MAAS 還不認識的機器 enlist；MAAS 沒有接手開機時就交給 firmware 的下一個 boot
  device。這很重要，因為 MAAS 只有看到 UEFI 開機時才會給
  Machine EFI 系統分割區；少了它，UEFI 的 disk deploy 會在安裝 GRUB 時失敗。同步
  建置通常只需數秒。
- **開機模式選單：** 兩種開機程式都會先在 Server 的 console（BMC KVM 或 VM
  console）顯示文字選單：**DHCP (default)** 或 **Static IPv4 address**；BIOS 另有
  iPXE shell。沒有按任何鍵時，10 秒後開始 DHCP，所以無人值守的 inspection 與
  deployment 只多等這 10 秒。DHCP 失敗時，BIOS 會顯示原因幾秒後回到選單，由選單的
  倒數重試。UEFI 會先列出 GRUB 可用的網卡（最多 64 張），同時向所有網卡要 DHCP 租約，再對
  有回應的網卡一次只試一張：單獨在那張網卡上取得 DHCP 租約，並確認透過它連得到 rack；所以
  本身有問題或接在其他網路的網卡，都會顯示自己的結果，並繼續嘗試下一張。沒有任何網卡連到
  rack 時，10 秒後改為逐張嘗試每一張網卡，按 Esc 回到選單。清單裡沒有出現的網卡，是 firmware 沒有交給 bootloader（例如它的 UEFI network
  stack 或 UEFI PXE 沒開），或它的 UEFI 驅動沒有啟動成功；請在 firmware 設定中開啟。
- **靜態 IPv4 位址：** 從清單選擇網卡（每一列顯示它的 MAC），再輸入 IPv4 位址、
  subnet mask（例如 `255.255.255.0`）與 gateway（rack 在同一個 subnet 時留空）。
  BIOS 上是一個表單：用方向鍵切換欄位、用 Backspace 修改，在最後一個欄位按 Enter
  或按 Ctrl-X 繼續。UEFI 上每個值是一列：選取它、輸入值後按 Enter；那裡不支援
  Backspace，打錯就再選一次那一列，最後選 **Continue**。rack 位址是 hostname 時，
  UEFI 還會詢問 DNS server；BIOS 需要以 IPv4 指定 rack。值不是位址或連不到 rack
  時，會回到設定畫面並顯示原因。這些值每次開機都要輸入，不會儲存。靜態位址只負責
  連到 rack：MAAS 在 enlist、commission、deploy 或 rescue 時仍會取得 DHCP 租約，
  所以這些流程仍需要該網路有 DHCP。完全沒有 DHCP 時，靜態位址只能讓已部署的
  Server 經由 ISO 從自己的磁碟開機。
- **範本變更後要 Rebuild：** 標示 **UEFI needs rebuild** 的 card 是在 UEFI 分流之前
  建置的。按 **Rebuild**（或 **More → Rebuild Boot ISO**）：swallow 會為同一個 rack
  render 目前的 script，並在同一個 URL 取代檔案，因此不需要改任何 Boot Media 設定。
  之後，使用它的每台 UEFI Server 在下次部署前要重新 inspect，讓 MAAS 記錄 UEFI 開機，
  並以含 EFI 系統分割區的磁碟配置重建。開機模式選單之前建置的 Boot ISO 只會走
  DHCP；Rebuild 後才有選單與靜態模式。
- **開機相容性：** 每個 ISO 內含 BIOS 用的 iPXE v2.0.0 與 UEFI x86_64 用的 GRUB。
  兩者都未簽署，因此使用它的 Server 必須關閉 Secure Boot。
- **管理少量設定：** 頁面不再使用 inventory table，而是每個已設定 ISO 一張 card。
  Card 會分開顯示 **Served**／**Not served** 與 **Used by N Servers**／**Not in
  use**，連到 provisioner Integration，並在 all-sites scope 顯示 Site。
  **Download** 固定顯示；**Technical details** 收納 ID、rack、BIOS 與 UEFI chain
  URL、ISO URL、SHA-256、iPXE version、大小，以及建置與 rebuild 資訊。**More** 可開啟
  render 後的開機 script（BIOS 的 iPXE、UEFI 的 GRUB）、Rebuild 或 Delete。只要仍有 enabled Server 使用，Delete 就會停用或被拒絕；swallow 用它開機的 machine 還沒
  出現為 Server 時，最長一天內也會被拒絕；
  刪除後會移除檔案，原本的 URL 也會停止運作。
- **逐台選擇：** 在 **Server → Summary → Management controller → Boot media**，
  **Enable Boot Media** 必須選擇為該 Server 自己的 provisioner 建置的 Boot ISO。
  若沒有可選項，請依連結前往 **Boot ISOs** 分頁建置。Enable 會執行 Redfish preflight；
  只有 BMC 掛載 ISO 並接受 boot override 後才保存設定。**Boot ISO** 欄會顯示名稱與
  BMC 掛載的 URL。
- **追蹤 preflight：** **Enable Boot Media**、**Change ISO** 與 **Re-apply**
  通常約需五分鐘，其中大部分是剛完成掛載後刻意等待三分鐘，讓 BMC 穩定掛載。
  Dialog 會顯示 progress bar、elapsed time、等待期間的剩餘時間，以及五個步驟：
  檢查 BMC（切換時也會退出上一個 ISO）、以 virtual CD 掛載 ISO、等待 BMC 穩定掛載、
  將接下來的開機導向 virtual CD，以及從 BMC 讀回兩項設定。各步驟會標示已完成、
  進行中或尚未開始；不需要執行的步驟會直接顯示為已完成，例如 BMC 已掛載該 ISO。
- **在背景繼續：** 以 **Continue in background** 關閉 dialog 不會停止 preflight。
  結束前，Boot media block 會顯示 **Applying** 與相同進度，並停用所有 action。
  頁面保持開啟時，成功或失敗結果會以 notification 顯示；重新載入或從其他 browser
  tab 開啟時，也能從 API 恢復進度。
- **操作與佈署：** enabled Server 會提供 **Change ISO**（preflight 會先退出目前
  ISO）、**Re-apply**、**Disable**、**Re-detect Redfish** 與 **Check BMC**。
  Disable 後仍保留選擇的 Boot ISO，供下次啟用：Boot media 區塊的 Boot ISO 顯示 N/A，啟用時預先選好保留的那一個。每次 OS deployment 都會先重新套用
  該 Server 的 Boot ISO，並為該次 deployment 凍結這個選擇；BMC 失敗時會停在
  Boot Media Task，修復後再 retry。失敗 Task 的 diagnostic 會說明是 BMC 拒絕帳號、
  拒絕請求還是沒有回應，以及 retry 前該修改什麼。
- **閱讀 Redfish 那一行：** BMC 廠商與韌體旁會顯示 swallow 如何辨識這台 BMC：
  **profile ami** 或 **profile supermicro** 代表 swallow 試過的 BMC 家族；其他 BMC
  顯示 **unverified BMC (standard Redfish only)**，只使用標準 Redfish 做法。未驗證的
  BMC 仍可能可以使用，由 preflight 判斷。BMC 拒絕 Boot Media 需要的請求（例如需要
  授權的功能）時顯示為不支援 Boot Media，並附上 BMC 自己的訊息；BMC 拒絕帳號時顯示為
  unreachable。
- **納管與檢視：** 這類網路上的 machine 還不是 Server，因此第一次 enlist 開機從
  **Servers → Add servers** 開始：swallow 會
  [透過它的 BMC 掛載 ISO](servers-and-infrastructure.md#透過-redfish-從-boot-iso-開機)，
  並在 Server 出現後啟用 Boot Media。若你自己在 BMC console 掛上 ISO URL，請在 Server
  出現後立即啟用 Boot Media。硬體檢視每次執行前都會套用 Boot Media，且在執行當下讀取
  設定，因此啟用後 retry 就會從 ISO 開機。

API 與 CLI 使用者可透過 `GET /api/v1/servers/{id}/boot-media` 查看進度；idle
時 `apply` 為 `null`，preflight 期間則包含 ISO ID、目前的 `probing`、`ejecting`、
`mounting`、`settling`、`directing` 或 `verifying` phase，以及 `startedAt` 與
`phaseStartedAt`；`phaseEndsAt` 只會在等待穩定掛載期間有值。
`swallow servers boot-media get <server>` 會在 `enable` 等待期間顯示相同進度。
每台 Server 同時只能執行一個
preflight；期間再次 enable 或 disable 會收到 HTTP 409。

從舊版 installation-supplied ISO 升級後，enabled Server 可能顯示 **Choose a Boot
ISO** 警告。選擇 Boot ISO 前，OS deployment 會以
`boot_media_not_configured` 停止；請透過 **Change ISO** 或 **Re-apply** 選擇。
選擇的 ISO 已刪除或無法提供時，面板會顯示 **The Boot ISO cannot be mounted**
警告，deployment 也會同樣停止。舊的 hand-made
`swallow-ipxe.iso` 與固定 URL 已不再提供。

## 硬體 inspection 與測試

在 Server 的 **Take action → Hardware checks** 中，**Inspect hardware** 會要求
provisioner 重新盤點 machine 硬體；MAAS 將此動作稱為 *Commission*。執行期間
Server 顯示 **Inspecting**；選擇 **Test** 執行 provider hardware test 時則顯示
**Testing**。Summary card 的 **Inspection** 欄位是 provider 上次的 inspection
result，例如 *Passed*。

硬體檢視是 `inspect-hardware` Workflow，只有一個 Job `ensure-inspected`：等待
provider 的 enrollment 結束、套用 Boot Media，再進行最多三次檢視。新納管的 Server
會自動開始。要求處理時，若 Server 的網路不是由 provisioner 的 DHCP 提供，請啟用
Boot Media，再 retry 該 Task 或重新選擇 **Inspect hardware**。細節與如何關閉自動
檢視，請見 [檢查硬體](servers-and-infrastructure.md#檢查硬體)。

## Release 與 recovery

Release 會讓 provider machine 回到 available pool，但不會刪除 Server。它可從
deployed、allocated、failed、broken 或 rescue state 執行，也可包含明確 erase
options。Action 接受後，Servers list 會在 provider 執行期間顯示 **Releasing**，
machine 回到 pool 後顯示 **Ready**；不需離開該頁即可追蹤這段轉換。

Recovery 會依 provider recovery policy 處理 allocated、failed、broken 或 rescue
state。若 memory-backed state 或 active work 可能遺失，必須閱讀 power-off warning。

OS deployment 失敗後，請從對應 Workflow retry 失敗的 `provision-os` Task。明確
retry 會先觀察 Server；要求的 image 已安裝且可連線時，不會重複寫入。若 provider
回報 `failed`、`allocated`、`broken` 或 `rescue`，swallow 會保留 static IP binding，
先讓 Server 回到 Ready，再以同一份凍結的 image、network 與 cloud-init intent
重新佈署。Worker turnover 造成的 activity retry 不會執行這種 destructive recovery。

若 `provisioning.inspectionRequired` 表示先前 UEFI inspection 留下的 boot disk
沒有必要的 EFI partition，disk deployment 會被拒絕。Retry 會在 recovery 前以
`inspection_required` 停止；請先執行 **Inspect hardware**，再開始新的 deployment。
RAM deployment 不受 disk layout 限制。

若 unfinished Workflow 仍佔用 Server，Release dialog 會列出它們。勾選
**Cancel blocking Workflows** 會要求取消這些 Workflow，並排入
Release。Failed Server 上的 **Cancel and recover** 會對
Recover 執行相同 hand-off。新 action 會等待 resource lease，不必稍後再手動送出。
若已完成的 external effect 仍可能有影響，請先檢查被取消的 Workflow。見
[Workflow](workflows.md#cancellation)。

## Network inspection

Network configuration 讀寫 provider-owned interface 與 link。部署時從三種
addressing mode 擇一：

- **Automatic** 要求 provider auto-assignment：由 MAAS 分配並記錄固定位址，不是由
  swallow 另建 address allocator。除非 boot NIC 已有明確的 Static 位址，每次部署都
  預選 Automatic。
- **DHCP** 由網路自己的 DHCP server 指派位址、gateway 與 DNS。DHCP 不是由
  provisioner 提供的網路可選用它，例如透過 Boot ISO 開機的 Server：在這類網路上，
  Automatic 可能配出站點 DHCP server 不知道、也可能租給另一台機器的位址。所選
  subnet 沒有 provisioner DHCP 且選擇 Automatic 時，Deploy OS 對話框與 Platform
  部署精靈會顯示警告說明這點；是否改用 DHCP 由你決定。
- **Static** 使用你為每台 Server 指定的位址。

Automatic 與 Static 部署的 DNS servers 來自 subnet 的 **Subnet DNS**；subnet 沒有設定時
使用 MAAS 自己的 DNS。可在 MAAS Integration 設定頁的 **Subnet DNS** 分頁
（Infrastructure → Integrations → 該 Integration）逐一設定：每個 subnet 的 **Apply DNS** 直接寫入
MAAS、不會隨 Integration 儲存，而且只影響 MAAS 之後開始的部署。同一份清單也標示
MAAS 是否負責該 subnet 的 DHCP。

## CLI

```bash
swallow provisioning images list --integration int1
swallow provisioning templates list --site-id site1
swallow provisioning boot-isos list --site-id site1
swallow provisioning boot-isos create --integration int1 --name rack-ipxe --rack 10.0.0.2
swallow provisioning boot-isos get iso1
swallow provisioning boot-isos delete iso1
swallow provisioning deploy --file deploy.yaml
swallow provisioning release --server server1 --erase
swallow servers inspect server1
swallow servers redfish-probe server1
swallow servers boot-media enable server1 --iso iso1
swallow servers boot-media disable server1
swallow servers boot-media get server1 --live
```

Structured payload 請使用 JSON／YAML request file，讓 fields 持續與
provider-owned contract 對齊。
