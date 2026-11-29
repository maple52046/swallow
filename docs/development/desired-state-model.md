# Desired-state 模型設計與規範

本文件是 swallow 管理受管資源的**上位模型**：哪些狀態由 swallow 擁有、provider 如何把它實現出來、
差異如何收斂、破壞性變更如何經 user 核准，以及執行狀態與 store 必須遵守的規則。所有開發都必須遵守；
功能規格（[os-provisioning.md](os-provisioning.md)、[platform-deployment.md](platform-deployment.md)、
[software-deployment.md](software-deployment.md) 等）在此模型之下描述各功能的細節。

> **本文件不重述決策**：為什麼由 swallow 擁有 desired state、為什麼採混合收斂，見
> [decision 069](../decisions/069-swallow-owns-desired-state.md)（swallow owns desired state）。core、provider adapter 與擴充模組的邊界見
> [core-and-extensions.md](core-and-extensions.md)（[decision 070](../decisions/070-core-providers-and-extensions.md)（core providers and extensions））。

> **目標模型與現況**：本文件描述目標模型與規則，不描述遷移路線。尚未遷移的功能維持現行行為，現行行為
> 仍以各功能規格為準；某個功能遷移到本模型時，在同一個變更中更新它的規格。

---

## 1. 目的與適用範圍

- **讀者**：設計新資源、新欄位或新動作，修改既有功能的所有權或收斂行為，或審查這類變更的開發者與 AI agent。
- **必須依本模型的工作**：
  - 新功能：新的受管資源、新欄位、新的改變外部世界的動作。
  - deployment 的新行為：OS 部署、Platform、Managed Software（含新增一種 kind），以及部署或 uninstall 計畫新組入的
    步驟（§1.1）。
  - 修改既有功能時，只要變更觸及**所有權**（某個欄位由誰寫入、誰是真相）或**收斂行為**（何時、如何改變
    外部世界），就要把該部分依本模型重做。只修錯誤、文字或不改所有權的行為，不需要遷移。
- **不在範圍內**：swallow 永不擁有的事實（§3.4）；單一功能的 Task 組成與 provider 細節（見各功能規格；計畫新組入
  的步驟仍先依 §1.1 判斷）；HTTP 路由與欄位（以 api-server 擁有的 API 契約為準）。

### 1.1 deployment 以 desired state 開發

deployment（把 OS、Platform 或軟體放到主機上，或把它們移除）以 desired state 的方式開發：user 或政策宣告主機應該
是什麼樣子，controller 依 desired 與 observed 收斂，主機上的內容是宣告式、冪等的 ensure。Platform 與 Node Exporter
已經是這樣（§4.4）；Server 的 OS 部署（deploy、release、recover）與其他 Managed Software 的 install、uninstall 尚未
遷移，仍是由 user 或計畫觸發、以 Workflow 執行的動作。在它們遷移之前：

- **新行為先設計成 desired 與收斂**：說明它的 desired、observed（來源與觀察時間）與收斂方式，能放進既有資源的 spec
  就擴充 spec，不新增另一條由動作觸發的路徑。
- **暫時做不到時才沿用動作**（資源尚未遷移、沒有 observed 的來源）：可以沿用現行的動作或在計畫中組入步驟，但要在
  該功能規格中寫明它是動作、哪些變化不會被發現（例如主機上被外部移除）、遷移後由什麼取代。動作的結果是
  last-applied，不得當成 desired 或 observed 使用。
- **主機上的內容一律 ensure**：playbook 與 Task 可以安全重跑，已經達成時不改變，遷移後才能直接由 controller 觸發而
  不改內容。

## 2. 核心概念

語言以 glossary 為準：[Desired State](glossaries/terms/desired-state.md)、
[Observed State](glossaries/terms/observed-state.md)、[Condition](glossaries/terms/condition.md)、
[Drift](glossaries/terms/drift.md)、[Convergence](glossaries/terms/convergence.md)、
[Change Plan](glossaries/terms/change-plan.md)、[Destructive Change](glossaries/terms/destructive-change.md)、
[Provider Interface](glossaries/terms/provider-interface.md)、[Provider Adapter](glossaries/terms/provider-adapter.md)。

- **Desired State（spec）**：user 要某個受管資源成為的樣子。swallow 擁有，store 是唯一真相來源。
- **Observed State（status）**：provider 回報的實際樣子，帶來源（哪個 Integration）與觀察時間。
- **Derived**：由 desired 與 observed 推導出的值（例如 Server Type、Allocation State），可隨時重算。
- **generation 與 observedGeneration**：spec 每次改變，資源的 `generation` 加一；controller 依某一版 spec
  完成一輪收斂後，把該版寫入 `observedGeneration`。兩者相等表示「目前的 status 是針對最新 spec 的結果」。
- **Condition**：status 中描述資源狀況的一組具名判斷（例如是否已實現、是否 drift、是否需要處理）。
- **Drift**：observed state 在 swallow 沒有要求的情況下偏離了 desired state。
- **Convergence**：讓 observed state 趨近 desired state 的持續過程。
- **Controller**：負責一種資源的收斂迴圈；比對 desired 與 observed，決定要直接收斂、產生 Change Plan，
  還是回報 drift。
- **Provider Interface 與 Provider Adapter**：core 定義的、和某類外部系統溝通的介面（port），以及實作它的
  adapter（例如 MAAS 是 OS provisioning 的 adapter）。規則見 [core-and-extensions.md](core-and-extensions.md) §3。
- **Destructive Change**：實現它會造成資料遺失、讓資源離開服務、中斷 workload，或無法以套回舊 spec 復原的變更。
- **Change Plan**：破壞性變更在執行前的預覽，經 user 核准後才執行。
- **Hold**：暫停某個資源的收斂；觀察與 drift 回報照常進行。

這裡的 Convergence 和既有的「reconcile」不同：現有的 provider reconcile 是把 provider inventory 同步進
swallow，屬於**觀察**（寫入 observed state）；Convergence 是依 desired state **改變外部世界**。

## 3. 所有權分類

### 3.1 每個欄位都必須分類

每個儲存的欄位恰好屬於以下一類，並在 domain 型別、API 契約與功能規格中可以看出它屬於哪一類（spec 或
status 的位置本身就是標示）。新功能在實作前，必須先列出每個欄位的類別。

| 類別 | 誰寫入 | 規則 |
| --- | --- | --- |
| desired | API（user、dashboard、CLI），或擁有它的上層資源 | 唯一真相來源；寫入者必須唯一且可追溯 |
| observed | 對應 provider adapter 的觀察路徑 | 帶來源與觀察時間；永遠不是寫入外部系統的依據 |
| derived | 由 desired 與 observed 計算 | 可以快取，但必須能重算；不得成為另一個 desired 欄位的唯一來源 |

### 3.2 desired

- 只由 API 寫入，或由擁有它的上層資源寫入。例如 Platform 的 spec 決定其 Server 的角色；這時該欄位的寫入者
  是 Platform，Server 自己的 API 不得再寫它。
- secret 也是 desired：以封存的形式保存，只寫不讀（write-only），不進入 Workflow history 或 log。
- desired 也可以由政策推導而不儲存：功能規格宣告一條政策，從其他 desired 與 observed 的事實得出資源應該是什麼
  樣子（目前只有 Node Exporter，見 [software-deployment.md](software-deployment.md)）。推導的 desired 沒有欄位，所以
  沒有寫入者、`generation` 與 conditions；改變政策是規格變更，要經過審查。
- 不是每個 observed 欄位都有 desired 對應：硬體 inventory、GPU inventory、provider 自己計算或維護的 tag 只有
  observed。

### 3.3 observed

- 只由 provider adapter 的觀察路徑寫入，帶來源 Integration 與觀察時間，沿用
  [Staleness](glossaries/terms/staleness.md) 的規則：provider 無法連線時，資料只是變舊，不會變成「已知是壞的」。
- 永遠不拿 observed 值寫回 provider，也不把 observed 值當成新的 desired（除非 user 明確 adopt，見 §6.3）。

### 3.4 swallow 永不擁有的事實

以下事實由各自的系統擁有，swallow 即時讀取或深度連結，不保存、不收斂，也不產生 drift（與
decision 069 相同）：

- metrics（時間序列）、alert 規則的評估與 firing 狀態、dashboard。
- workload 的排程與佇列（Slurm、Kubernetes 的工作）。
- 受管 Platform 內部的資源：Kubernetes 物件、Slurm 的 partition、node 狀態與 job。
- 硬體的歷史紀錄（swallow 只觀察目前的硬體）。

## 4. Resource 模型

### 4.1 形狀

每個受管資源由以下部分組成：

- **identity**：swallow 核發的 id，不使用 hostname、IP 或 provider id 當身分。
- **spec**：desired 欄位，以及 `generation`。
- **status**：observed 與 derived 欄位、`observedGeneration`，以及 `conditions[]`。

### 4.2 Condition

每個 Condition 有 `type`、`status`（`true | false | unknown`）、`reason`（短代碼）、`message`（給人看的說明）、
`lastTransitionTime` 與 `observedGeneration`。所有資源共用以下 type；功能可以增加自己的 type，但不得改變
這些 type 的意義。值集以 glossary 的 [Condition](glossaries/terms/condition.md) 為準。

| type | `true` 的意思 | 常見的 `false`／`unknown` reason |
| --- | --- | --- |
| `realized` | observed state 已符合目前的 spec | `converging`、`capability_missing`、`awaiting_approval`、`failed`、`provider_unreachable` |
| `drifted` | 有 observed 欄位在 swallow 沒有要求的情況下偏離 spec | — |
| `requires_attention` | controller 已停止自動嘗試，需要 user 處理 | — |
| `held` | 收斂被暫停（§6.4） | — |

`realized=false` 加上 reason `capability_missing` 表示 provider 沒有能力實現某個欄位；desired 值照樣保留。

### 4.3 現有資源的目標分類

下表是遷移時的起點，不是現行行為。每個資源遷移時，在其功能規格中逐欄定案；表中標「待定」的項目在遷移時
決定，不得在其他地方先行決定。已經遷移的資源列在 §4.4。

| 資源 | desired | observed | 備註 |
| --- | --- | --- | --- |
| Server | OS 部署意圖（OS Image、Deploy Target、網路意圖、Deployment Template 參照）、Zone／Pool placement、user 指派的 tag、Boot Media 設定、Server Default User、Power Configuration | OS Provisioning State、硬體與 GPU inventory、位址、power 狀態、membership、health、provider 自己計算或維護的 tag | tag 與 Zone／Pool placement 已遷移（§4.4）；Power Configuration 目前在 capable provider 上由 provider 擁有；power on／off 是 desired power 狀態還是保留為動作：待定；Server Lock 改為 swallow 的 hold 還是維持 provider 擁有：待定 |
| Platform | type、拓樸、各 Server 的 Node Role、功能開關（GPU Operator、Omnistat、Device Metrics Exporter 等）與版本 | 叢集 membership、連線狀態、各功能的狀態讀回 | Platform Lifecycle State 改由 conditions 與 Workflow 推導；Platform Claim 是由 spec 的 target 推導的欄位，與 spec 在同一個 transaction 寫入 |
| Managed Software（Software Assignment） | kind、variant 或 role、版本 | 已套用的狀態與版本 | 現行的 Software Assignment 記錄最後一次安裝的 spec 與結果（last-applied），安裝由 user 或計畫觸發，沒有 controller 依 observed 收斂（§1.1）；Node Exporter 與 directory client 已遷移（§4.4） |
| Zone | 存在與否、名稱、說明 | provisioner 中的實現狀態 | 已遷移（§4.4） |
| Pool | 存在與否、名稱、說明 | — | 只有 desired，不由 provisioner 實現（§4.4） |
| SSH Key | 公鑰與用途 | 各 provisioner 的同步狀態 | 已遷移（§4.4） |
| OS Image | swallow 的命名與 `defaultUser` 等 metadata | provider 擁有的 artifact 本身 | 已遷移（§4.4）；Provider Data Overlay 隨之淘汰 |
| Deployment Template | 可重用的部署意圖 | — | 只有 desired；它是 Server desired state 的輸入，自己不被實現 |
| Provisioner 設定（HTTP Proxy、Subnet DNS） | 設定值 | provider 目前的值 | 已遷移（§4.4）；外部的改動是 drift |
| user-defined Validation Suite | 名稱、script、執行身分、timeout、impact | — | 只有 desired，自己不被實現；一開始就依本模型設計（[validation.md](validation.md) §2.2） |
| Validation Schedule | suite、目標、參數、trigger、是否啟用 | — | 由 controller 受理 run；一開始就依本模型設計（§4.4） |

Validation Run 不是受管資源：它是動作的紀錄，請求在受理時寫入一次，結果是判定它的 Task 回報的 observed，status 與
verdict 是 derived（[validation.md](validation.md) §4.1）。

### 4.4 已遷移的資源

遷移分兩段進行（遷移第一段、遷移第二段；與 core-and-extensions.md §10 模組演進的「階段」無關）。遷移第一段是由
provisioner 以短的呼叫實現的欄位，依 [decision 071](../decisions/071-provisioner-realized-desired-state.md)（provisioner
realized desired state）；遷移第二段（Power Configuration、Server Default User、Boot Media）還沒有設計，071 只決定了
Power Configuration 這類欄位的 drift 只回報。已遷移的資源與其規格列在下面，尚未列出的資源維持現行行為：

| 資源 | spec | controller | 規格與契約 |
| --- | --- | --- | --- |
| Server 的手動 tag | `spec.tags`：Server 必須帶的手動 tag 全集；自動 tag（provisioner 自己算或自己維護的）只觀察，不進 spec，也不是 drift | Server controller：補上缺少的、移除多出的手動 tag；provisioner 沒有 tag 能力時 `capability_missing`。Site 範圍的刪除與改名由 API 先改寫所有 spec、再同步呼叫 provisioner；自動 tag 的移除與刪除是 API 同步執行的動作 | glossary [Tag](glossaries/terms/tag.md)、[os-provisioning.md](os-provisioning.md) §2、[server-tags.md](../../api-server/docs/development/api-contracts/api-server/server-tags.md)、[servers-list.md](../../api-server/docs/development/api-contracts/api-server/servers-list.md#spec-and-status) |
| Server 的 placement | `spec.zoneId`、`spec.poolId`：以 id 指向 catalog；`zoneId` 的 `null` 為 provisioner 的預設 zone，`poolId` 的 `null` 為不在任何 Pool | Server controller：以 Zone 在該 provisioner 上的名稱移動 machine；Zone 尚未建立時等待。Pool 的 placement 不需要實現 | [os-provisioning.md](os-provisioning.md) §8、[infrastructure.md](../../api-server/docs/development/api-contracts/api-server/infrastructure.md#server-placement) |
| Zone 的 catalog | 名稱與說明 | catalog controller：在 Site 的每個 provisioner 建立、改名、改說明；接管只存在於 provisioner 的 zone；刪除由 API 同步執行 | glossary [Zone](glossaries/terms/zone.md)、[os-provisioning.md](os-provisioning.md) §8 |
| Pool 的 catalog | 名稱與說明，installation 層級 | 無：只存在於 swallow，不需要 provider 實現，所以沒有 controller、generation 與 conditions | glossary [Pool](glossaries/terms/pool.md)、[os-provisioning.md](os-provisioning.md) §8、[identity-and-access.md](identity-and-access.md) |
| Provisioner HTTP Proxy | 每個 provisioner Integration 的 mode 與 URL | HTTP Proxy controller：寫入並讀回；第一次讀取接管 | glossary [Provisioner HTTP Proxy](glossaries/terms/provisioner-http-proxy.md)、[os-provisioning.md](os-provisioning.md) §7 |
| Subnet DNS | 每個 provisioner subnet 的 DNS server 清單 | Subnet DNS controller：寫入並讀回；接管新 subnet、移除已消失 subnet 的設定 | glossary [Subnet DNS](glossaries/terms/subnet-dns.md)、[os-provisioning.md](os-provisioning.md) §6.4 |
| SSH Key | 要登錄的金鑰（名稱、用途、公鑰材料）；只有 Deployment Key 與 admin 的 Access Key 登錄到 provisioner | SSH Key controller：每個 provisioner 一次同步，只移除 swallow 登錄過的金鑰；resync 補回被刪除的金鑰 | glossary [SSH Key](glossaries/terms/ssh-key.md)、[access-and-credentials.md](access-and-credentials.md) §5 |
| OS Image metadata | 每個 provider image 的名稱、OS、release、tags 與 `defaultUser` | 無：不需要 provider 實現，所以沒有 controller、generation 與 conditions；讀取時合併到 live catalog | glossary [OS Image](glossaries/terms/os-image.md)、[os-provisioning.md](os-provisioning.md) §4.1 |
| Platform | type、拓樸、各 Server 的 Node Role、功能開關與版本（type 模組定義 schema） | Platform controller：接管最近一次部署的紀錄；非破壞性變更以 Workflow 收斂，破壞性變更產生 Change Plan（§5.2） | glossary [Platform](glossaries/terms/platform.md)、[platform-deployment.md](platform-deployment.md)、[platforms.md](../../api-server/docs/development/api-contracts/api-server/platforms.md) |
| Node Exporter（Managed Software） | 無：desired 由政策推導（§3.2），存在、`deployed`、沒有 lock、Site 啟用 automation 的 Server 應該有它 | Node Exporter controller：缺少或 `absent` 時以 Workflow 安裝，`failed` 依退避重試，`installed` 但 Site Prometheus 持續收集不到時重新安裝（auto-correct），不卸載 | [software-deployment.md](software-deployment.md) 的 Node Exporter、[monitoring.md](monitoring.md) §4.1、[software.md](../../api-server/docs/development/api-contracts/api-server/software.md#node-exporter) |
| Directory（帳號、群組、SSH 公鑰、Host Access、sudo 規則） | 無：desired 由 User、Pool Membership、Sudo Policy、access settings、Access Key、Server placement 與 Platform 推導（§3.2），Directory 只是實現的目標，可由 store 重建 | Directory controller（一個 key）：每一輪算出完整內容並套用，內容 hash 不變時略過變化觸發的那一輪，resync 一律比對並修正；群組的 `gidNumber` 第一次需要時分配 | glossary [Directory](glossaries/terms/directory.md)、[identity-and-access.md](identity-and-access.md) §7、[access 契約](../../api-server/docs/development/api-contracts/api-server/access.md) |
| Directory client（Managed Software `sssd`） | 無：desired 由政策推導，與 Node Exporter 同一套 coverage，但不含仍在執行加入時 OS 的 Server，只在 installation 有 Directory 時 | 同一個 ensure controller（名稱 `sssd`）：Directory 第一次套用成功之後才安裝；缺少或 `absent` 時安裝（只有 admin 能 uninstall，之後會再安裝），`failed` 依退避重試，不卸載 | [identity-and-access.md](identity-and-access.md) §9、[software.md](../../api-server/docs/development/api-contracts/api-server/software.md#directory-client-sssd) |
| Local Repository | 每個 Site 的 user 來源（`spec.sources`）與部署怎麼使用它（`spec.mode`：`upstream`、`cache`、`offline`）；模組宣告的 `artifacts` 由 release 編入的模組決定，不儲存 | Local Repository controller：模式是 `cache` 或 `offline` 時，把兩者的合併經 Site 的 `repository` Integration 收斂到 provider，讀回每個來源、檔案與 image 的同步狀態（含來源是否提供中）；每一輪都 ensure，provider 中被刪除的內容在下一輪補回；`upstream` 時不收斂，只記 `ready` 為 `false`（`not_serving`） | glossary [Local Repository](glossaries/terms/local-repository.md)、[local-repository.md](local-repository.md)、[local-repository 契約](../../api-server/docs/development/api-contracts/api-server/local-repository.md) |
| Validation Schedule | `spec`：suite、目標（Server 或 Platform）、參數、trigger（cron 加時區，或部署成功後）、`enabled` | Validation Schedule controller：到期或目標部署成功時受理一次 Validation Run，記錄下一次時間與最近的 run；錯過的時間只補一次，目標被佔用時略過；suite 或目標消失時 `realized=false` | glossary [Validation Schedule](glossaries/terms/validation-schedule.md)、[validation.md](validation.md) §6、[validation 契約](../../api-server/docs/development/api-contracts/api-server/validation.md) |

遷移第一段的資源都已遷移；Platform 與 Node Exporter 不屬於這兩段，Platform 另依 §5.2 遷移，Node Exporter 是第一個由政策
推導 desired 的資源，Local Repository、Validation Schedule、Directory 與 directory client 是一開始就依本模型設計的新資源。遷移第二段的資源（Power Configuration、Server
Default User、Boot Media）尚未遷移，維持現行行為。

遷移後有 spec 的資源共同遵守（由政策推導 desired 的資源沒有 spec，不適用前兩點）：

- API 以 spec／status 呈現（§11.1），遷移前的欄位在同一個變更中移除。
- 第一次觀察即接管（§6.5）。
- Server 記錄它的 origin：`discovered`（provisioner 自行 enlist）、`enrolled`（swallow 註冊）或 `imported`（以既有 OS
  註冊，不重裝）。不論 origin，Server 的 desired 欄位都屬於 swallow；machine 從 provisioner 消失時，`realized`
  為 `false`、reason 為 `provider_missing`，swallow 不會自動重建它。

## 5. 收斂模式

### 5.1 判斷準則

一個變更只要實現它會造成以下任一結果，就是**破壞性**：

1. 抹除或取代主機上的資料（重裝 OS、清除磁碟）。
2. 讓 Server 離開服務或離開 Platform（release、recover、uninstall、移除成員、變更 Node Role）。
3. 中斷正在執行的 workload（重開機或關閉使用中的主機、會重啟 Platform daemon 的重設定）。
4. 無法以套回舊 spec 的方式復原。

其他變更是**非破壞性**的。無法確定時歸為破壞性。功能規格可以把某個變更降級為非破壞性，但必須寫出理由；
降級是規格變更，要經過審查。

### 5.2 初版分類

下表是資源遷移時的分類依據；資源遷移前（不在 §4.4 的資源，例如 Managed Software、Server 的 Release／Recover）
維持現行行為，不走 Change Plan。

| 非破壞性：controller 自動收斂 | 破壞性：先產生 Change Plan |
| --- | --- |
| tag、Zone／Pool placement、名稱與說明 | 在已部署的 Server 上重新部署 OS |
| Boot Media 設定（在下一次開機前套用） | Release、Recover |
| SSH Key 同步、Subnet DNS、HTTP Proxy | 建立 Platform（安裝到 target）、uninstall Platform |
| Power Configuration 的參數 | 變更 Node Role、從 Platform 移除 Server |
| 在 `ready` 的 Server 上部署 OS | 卸載 Managed Software |
| 安裝 Managed Software | 關閉使用中主機的電源 |

灰色地帶在對應功能遷移時依 §5.1 定案。Platform 的分類（2026-11-01 定案）：

| 變更 | 分類 | 理由 |
| --- | --- | --- |
| 加入新成員（新的 worker 或 compute node；`ready` 的 Server 先部署 OS） | 非破壞性 | 既有成員與 workload 不受影響 |
| 版本升級（k0s、GPU Operator release） | 破壞性 | 重啟 k0s、kubelet、containerd 或使用 GPU 的 pod；降級不保證可行 |
| 啟用 GPU Operator | 非破壞性 | 只新增 user |
| 停用 GPU Operator、變更它的設定 | 破壞性 | GPU workload 失去 device plugin，或使用 GPU 的 pod 重啟 |
| 啟用或停用監控功能（Omnistat、Device Metrics Exporter） | 非破壞性 | 只增減 exporter 與監控元件，不中斷 Slurm 工作 |
| 啟用 Kubernetes 的 Node Problem Detector（2026-11-29 定案） | 非破壞性 | 只在每個節點加一個回報問題的 DaemonSet 與它的 node condition，workload 不受影響；以重跑可收斂的部署安裝 |
| 停用 Kubernetes 的 Node Problem Detector（2026-11-29 定案） | 需要 Change Plan | 不中斷 workload，但移除 detector 與它的 node condition 後，叢集裡作用在 node condition 上的元件（例如自動修復）不再看得到節點的問題，也沒有任何警示，所以先讓人看到再執行；核准後以重跑部署移除。與停用 GPU Operator 同一次寫入時擋下 |
| 開始或停止 GPU Operator 的 Auto Node Remediation（2026-11-30 定案） | 需要 Change Plan | 開啟後 operator 在 swallow 之外 taint、drain 並可能重開被回報的節點，關閉則讓有問題的節點留在服務中，兩個方向都改變節點在出問題時的命運，所以先讓人看到；比較的是生效值，所以設定省略時，跟著啟用 Node Problem Detector、Device Metrics Exporter 或 GPU Operator 而開始生效也需要 Change Plan。核准後以 GPU Operator 的 Task 收斂（[platform-deployment.md](platform-deployment.md) §2.3.5） |
| 變更 Kubernetes 的 Node Problem Detector 自訂 monitor（2026-11-30 定案） | 非破壞性 | 只改變 detector 檢查什麼與它設定的 node condition：detector pod 以新設定重啟，workload 不受影響；套回舊 spec 就以同一次重跑部署回到原狀，不再設定的 condition 從節點刪除。detector 關閉時只保留在 spec，不分類 |
| 變更 GPU Operator 的 Remediation Mappings（2026-11-30 定案） | 需要 Change Plan | 改變 operator 在 swallow 之外如何 drain、重開與測試被回報的節點，或讓新的 condition 開始觸發修復，和開始 Auto Node Remediation 一樣先讓人看到；只在 Auto Node Remediation 保持生效時分類，核准後以 GPU Operator 的 Task 收斂（[platform-deployment.md](platform-deployment.md) §2.3.5） |
| 啟用或停用 Omnistat 的 hardware counters（2026-11-09 定案） | 非破壞性 | 只改變 compute node 上 Omnistat exporter 收集什麼與它的 `CAP_PERFMON`：exporter 以新設定重啟，Slurm daemon 與執行中的工作不受影響（§5.1 第 3 點不成立）；套回舊 spec 就以同一個 Workflow 回到原狀（第 4 點不成立）。不能收集的 node 照部署時的規則降級，不讓變更失敗 |
| 第一次啟用 workload storage 或 container runtime | 非破壞性 | 加入新的能力，不影響執行中的工作 |
| 變更或停用 workload storage、container runtime | 破壞性 | 重新掛載或改變工作的執行環境 |
| 網路身分（`podCidr`、`serviceCidr`、`apiVip`、Slurm `clusterName`） | 不可變更 | 改變等於重建叢集；寫入回 `409`，要改就 uninstall 後重新建立 |
| 移除 Slurm compute 成員（2026-11-14 定案，[decision 083](../decisions/083-platform-member-scaling.md)（Platform member scaling）） | 破壞性，可執行 | 成員離開 Platform（§5.1 第 2 點）；核准後以 scale-in Workflow drain、重新設定留下的成員、清理並依請求釋放離開的成員 |
| 新增 Slurm compute 群組或 partition、變更 partition 的限制、預設或群組、變更群組的 template 或預期 GPU 數 | 非破壞性 | 只改變之後裝機的方式或排程設定，以 `scontrol reconfigure` 套用，執行中的工作不受影響 |
| 移除 Slurm partition | 破壞性 | 送進該 partition 的工作失去佇列；還有排隊或執行中的工作時擋下並顯示數量，數量讀不到也擋下 |
| Platform 產生 Deployment Template（已套用的 Platform） | 需要 Change Plan | 不改變主機，但會在 provisioner Integration 建立一份 user 沒有親手建立的 template，所以先讓人看到再建立；第一次部署時隨安裝的 Change Plan 一起核准 |
| Slurm control plane（controller、login）的增減或角色變更、同一次變更同時加入和移除成員、移除最後一個 compute | 擋下 | swallow 這次只擴縮 compute；寫入回 `409` 並說明原因 |

swallow 還沒有自動化的破壞性變更（Kubernetes 移除成員、改變 Node Role、版本升級等）仍可寫入 spec，它的 Change Plan
帶「swallow 還不能執行」的阻擋事項而無法核准；還沒有自動化的非破壞性變更直接拒絕寫入。type 模組明確擋下的變更（上表最後一列）
是非破壞性時直接拒絕寫入，是破壞性時同樣以阻擋事項留在 Change Plan。

Platform 的 controller 在 worker 執行：第一次看到沒有 spec 的 Platform 時，由最近一次部署的紀錄接管（generation 1，
已 active 的 spec 視為已套用）；讓 present spec 的成員都有 Platform Claim；非破壞性變更以 type 模組指定的 Workflow
收斂（Kubernetes 加入成員是對所有成員重跑可收斂的部署；Slurm 加入 compute 成員是只安裝、只驗證新成員的
`scale-out-slurm` Workflow，其他成員原地重新設定，Platform 維持 active；只切換 Omnistat 的 hardware counters 是只跑
`configure-omnistat` 的 Workflow，Platform 維持 active；Slurm 只改群組與 partition 的變更是只原地重新設定排程的
`reconfigure-slurm` Workflow，不重新部署成員，Platform 同樣維持 active；只改變 template 引用的變更不跑 Workflow，在接受 realization 的
transaction 內建立 template 後直接記為已套用）；核准的 Change Plan 由它 apply；Workflow 成功後把當時那個 generation
的 spec 記為已套用。同一個 generation 的 Workflow 失敗後不自動重啟，由 user 重跑或寫入新的 spec；新的 spec
取代失敗的舊 generation 時，舊 generation 仍停在 `requires_attention` 的 Workflow 會佔著 target，controller 先取消它
（原因 `Superseded by a newer spec of its Platform.`），等它結束後才啟動新 generation 的 Workflow。成員的
observed membership 與已套用的 spec 不同時回報 `drifted`。spec 中內嵌的 cloud-init user data 以 credential key 加密
保存。

Managed Software 的版本升級仍待該功能遷移時定案。

### 5.3 非破壞性收斂

- controller 發現差異就收斂，不需要核准。
- 短的動作由 controller 直接經 provider interface 執行；長的動作（例如部署 OS、安裝軟體）以 Workflow 執行，
  Workflow 由 controller 建立，不需要核准。
- 收斂失敗時依 §7.5 退避，最後轉為 `requires_attention`。

### 5.4 Change Plan

- **內容**：target 資源；每個資源要做的動作（從目前的 observed 到 desired、是否破壞性、原因）；計算時依據的
  spec `generation` 與 observed 的觀察時間；預期影響（例如哪些 Server 會離開服務）；阻擋事項（preflight 失敗）。
- **狀態**：`pending_approval → approved → applied`，或結束於 `rejected`、`superseded`、`expired`。值集以 glossary
  的 [Change Plan](glossaries/terms/change-plan.md) 為準。
- **核准**：由有權限的 user 核准整份 plan；第一版不支援部分核准。核准後 plan 內容不可變。user 在送出變更的請求中
  明確確認（dashboard 的確認對話框、CLI 的確認參數）就是核准：plan 在同一個 transaction 內以 `approved` 存入。
  以下情況 plan 停在 `pending_approval`，等另外的核准：送出時沒有確認、有阻擋事項、由 swallow 自己提出（例如重算後
  動作不同），或 installation 的 Change Plan 政策（執行期的安全開關，預設送出即核准）要求另外核准。
- **過時偵測**：apply 前重新計算。spec 的 generation 已改變，或 observed 的變化讓動作清單不同時，plan 轉為
  `superseded`；動作清單不同且仍是破壞性時，同時提出一份新的 plan 等核准，因為沒有人核准過它現在要做的事。
  不影響動作清單的觀察變化不會讓 plan 失效。
- **到期**：plan 有有限的有效期間，因為它依據的 observed 會變舊。
- **一個資源同時只有一份未完成的 plan**：新的 spec 變更會讓尚未 apply 的 plan 轉為 `superseded`。
- **apply**：產生一個 Workflow，Workflow 記錄 plan id；plan 記錄 Workflow id。
- **實作**：[decision 076](../decisions/076-change-plans.md)（change plans；plan 存成 convergence 的獨立文件、由資源的 controller
  重算後 apply、24 小時到期）；API 見 [change-plans.md](../../api-server/docs/development/api-contracts/api-server/change-plans.md)。

## 6. Drift 政策

### 6.1 偵測與回報

- controller 每次比對時檢查 drift：observed 曾經符合 spec（或 swallow 沒有進行中的收斂），之後卻在 swallow
  沒有要求的情況下改變。
- drift 以 `drifted` condition（列出偏離的欄位）與 timeline event（偵測到、消失）回報。
- 只有 observed 的事實（例如硬體）改變不是 drift，而是新的觀察；它可能影響其他 condition（例如部署資格）。

### 6.2 預設不自動修正

- drift 只回報，不自動修正。
- 某個欄位可以在其功能規格中明確宣告為 auto-correct，條件是修正它屬於非破壞性，而且規格寫出理由。
- auto-correct 的修正時機（decision 071）：spec 改變時立即收斂；drift 由例行的觀察偵測並以 `drifted` 回報，在
  controller 的定期 resync（預設 10 分鐘，`SWALLOW_API_CONTROLLER_RESYNC_INTERVAL`）時修正，不持續監控 provider。
  修正寫入 timeline。
- 修正錯值會讓硬體失去控制的欄位（例如 Power Configuration）只回報 drift，由 user 選擇 adopt 或 reapply（§6.3）。

### 6.3 外部操作

有人直接在 provider 或 Platform 上操作（例如 MAAS UI、`kubectl`、手動 SSH）時，swallow 不會默默接受新值，
而是回報 drift。user 有兩個選擇：

- **adopt**：把 spec 改成目前的 observed 值。這是一般的 spec 寫入，走同樣的 API 與審計。
- **reapply**：重新實現 desired state。非破壞性時直接收斂，破壞性時產生 Change Plan。

swallow 永不擁有的事實（§3.4）不會產生 drift。

### 6.4 Hold

- 以下情況暫停收斂：Server 在 Rescue Mode、Server 被 lock、user 明確 hold、資源由未結束的 Workflow
  擁有（[workflow-execution.md](workflow-execution.md) §4）。所有權沒有 TTL，Workflow 結束時在同一個 transaction
  中釋放；controller 監看所有權的變化，所以釋放後立即收斂，不等下一次 resync。
- hold 期間觀察與 drift 回報照常進行；controller 不執行收斂動作。Change Plan 可以產生，但要等 hold 解除才能
  apply；明確允許的回復動作（例如對 rescue 中的 Server 做 Recover）除外。
- hold 以 `held` condition 與原因呈現。

### 6.5 第一次觀察即接管

資源還沒有 spec 時，controller 第一次觀察到它，就把 provider 目前的值寫成 spec，`generation` 與
`observedGeneration` 同時設為 1，不對 provider 做任何寫入（decision 071）。這同時涵蓋升級時既有的資料與
provisioner 自行 enlist 的 machine，所以 schema migration 不需要連線 provider。

## 7. Controller 規範

### 7.1 一種資源一個 controller

controller 框架由 core 提供；資源的 spec schema 可以由擴充模組定義（見
[core-and-extensions.md](core-and-extensions.md) §6），但收斂迴圈的規則一律相同。

### 7.2 level-triggered 與 idempotent

- controller 依**目前的** desired 與 observed 決定動作，不依事件內容；事件只負責喚醒它。漏掉事件不得遺失工作。
- 同樣的輸入執行兩次，結果與執行一次相同。

### 7.3 只透過 provider interface 改變外部世界

controller 不直接呼叫廠商 SDK 或 API，也不知道是哪個 adapter 在實現它（見
[core-and-extensions.md](core-and-extensions.md) §3）。

### 7.4 每個欄位只有一個寫入者

- spec：API 或擁有它的上層資源（§3.2）。
- observed：provider adapter 的觀察路徑。
- conditions 與 `observedGeneration`：該資源的 controller。

兩條路徑寫同一個欄位是設計錯誤，不得以「後寫者勝」或修復 sweep 處理。

### 7.5 觸發、退避與失敗

- **觸發來源**：store 的 change feed（spec 與 observed 的變化）、定期 resync，以及 user 要求的立即收斂。
  change feed 觸發時只收斂 spec 的變化並回報 drift；auto-correct 欄位的 drift 在 resync 時修正（§6.2）。
- **退避**：暫時性錯誤（provider 無法連線、逾時）採有上限的指數退避並持續重試，`realized` 為 `false`、reason
  `provider_unreachable`。
- **放棄**：永久性錯誤（provider 拒絕）設定 `requires_attention` condition 與正規化的錯誤，停止自動嘗試，
  直到 spec 改變（`generation` 增加）或 user 要求重試。缺少能力是 `realized=false`、reason `capability_missing`，
  不是失敗。
- **並行**：controller 不對由未結束的 Workflow 擁有的資源動作（§6.4）。

### 7.6 執行位置

controller 不在 API process 執行，目前在 worker process。同一種 controller 同一時間只有一個 active instance，
以 store 中帶 TTL 的 lease（`controller_leases`）保證：持有者定期續租，process 停止後 lease 過期，由其他 instance
接手。這個 lease 與 Workflow 的資源所有權是不同的紀錄：後者沒有 TTL。

每種 controller 可以宣告自己的 resync 間隔；未宣告時使用 `controllerResyncInterval`（預設 10 分鐘）。派發
Workflow 的 `workflow-dispatch` 也是一個 controller，resync 間隔為 `workflowResyncInterval`（預設 30 秒），因為
execution 遺失不會出現在 change feed 上（[workflow-execution.md](workflow-execution.md) §10）。

把外部系統讀成 observed state 的工作（provisioner 的 machine、GPU inventory、Platform 成員、BMC 能力）不是 controller：
它沒有 key、不收斂 desired state，而是 worker 的 periodic pass，以同一種 lease（`periodic:<name>`）保證同一時間只有
一個 active instance，取得 lease 時跑一次、之後依各自的間隔執行。它只寫 observed 欄位（§7.4）。

## 8. Provider 在收斂中的角色

介面與 adapter 的一般規則見 [core-and-extensions.md](core-and-extensions.md) §3。在收斂中：

- adapter 宣告自己的 capability。有能力就實現 desired state；沒有能力時，controller 回報 `realized=false`、
  reason `capability_missing`，desired 值照樣保留。swallow 不再為沒有能力的 provider 建立同形狀的 fallback
  （取代 decision 069）。
- adapter 只回報 observed state，永遠不寫 desired state，也不決定政策。
- adapter 把錯誤分成暫時性、永久性與缺少能力三類，由 controller 決定退避或放棄。
- 目前以 write-through 方式設定的 provider 設定（HTTP Proxy、Subnet DNS、Power Configuration）遷移後是 swallow
  的 desired 欄位；從 provider 讀回的值是 observed，兩者不同時就是 drift。

## 9. 執行與 Workflow executor

- **Workflow 是 swallow 擁有的執行狀態**。Workflow 與其 Task 的狀態、attempt 與結果以 store 中的紀錄為唯一
  真相。Workflow 的語意——Task DAG、attempt、重試、取消、fencing、等待 user——由 core 定義（目前的行為見
  [workflow-execution.md](workflow-execution.md)）。
- **Workflow executor 是 provider interface**，目前的 adapter 是 Temporal。executor 負責執行與 durable 等待；
  Temporal 的型別與概念（workflow context、activity options、history event）不得越過 adapter。
- **狀態轉換只有一個寫入者**：core 的 Workflow service。executor adapter 的 activity 呼叫它回報進度；API 只寫入
  intent 與命令（例如取消要求），不直接改寫狀態。
- **受理與派發**：API 在同一個 transaction 中寫入 Workflow intent 與相關的 domain 變更；API process 不連
  executor。worker 的 `workflow-dispatch` controller 從 change feed 看到 Workflow 與命令（取消、Task 重試），派發
  run 並送達命令，不靠多個 process 輪詢。
- **派發世代**：每次派發世代加一，舊世代的寫入被拒絕，舊的 run 不再產生副作用；資源由 Workflow 在生命週期內擁有，
  沒有 TTL。
- **execution 遺失**：executor 沒有某個未結束 Workflow 的 execution 時，dispatcher 依 store 中的狀態重新派發；已成功
  的 Task 因為是 idempotent 的 ensure 且結果已記錄，不會重做；結果無法證明的 Task 交給 user。
- **來源**：Workflow 由三種方式產生：user 的明確要求、controller 的非破壞性收斂（§5.3）、核准的 Change Plan
  （§5.4）。

## 10. Store 規範

### 10.1 規則以 port 表達

store 規則與資料庫引擎無關：

- **transaction port**：
  - 跨文件或跨資料表的不變式必須在同一個 transaction 內完成，例如 Platform 與其 Server 上的 Platform Claim。
  - transaction 的 callback 不得有外部 I/O（provider 呼叫、HTTP、檔案，讀取也一樣），而且必須可以重跑，因為
    資料庫可能在暫時性錯誤時重試整個 transaction。需要外部資料的流程分兩段：先在 transaction 外完成讀取與規劃，
    再在 transaction 內寫入。
  - transaction 內不得以「寫入被拒（例如 duplicate key）之後再做別的事」作為正常流程：被拒的寫入會讓資料庫中止
    transaction，之後的每個操作都失敗。冪等的寫入改用條件式寫入（例如只在不存在時插入的 upsert）。
  - 事件在 commit 之後才發布；transaction 失敗時不得有任何事件送出。
- **change feed port**：store 的變化通知，是 controller 與事件流（例如 SSE）的觸發來源，讓不同 process 的寫入
  都能被看到。

### 10.2 目前的實作

- MongoDB single-node replica set，以多文件 transaction 實作 transaction port，以 change stream 實作 change feed port。
- 所有 process 在啟動時檢查 store 支援 transaction 與 change feed，不支援時拒絕啟動。

### 10.3 禁止

- 不得以補償（先寫再刪）或修復 sweep 取代 transaction。
- 不得讓資料庫特有的型別或語意越過 store adapter，例如 `bson` 型別、Mongo 的 update operator、change stream 的
  resume token。日後遷移到 PostgreSQL 時，應該只需重寫 store adapter。

### 10.4 測試

- domain 與 application 的 unit test 以 fake transaction 驗證 use case 確實在 transaction 內寫入，以及事件只在
  成功後發布。記憶體 fake 無法 rollback，所以「失敗時沒有任何寫入」由下面的整合測試驗證。
- store adapter 的整合測試在 replica set 上執行。

## 11. API 與 UI 慣例

### 11.1 API

- desired state 以宣告式資源表達：`PUT`（整份）或 `PATCH`（部分）寫入 spec，回應同時帶 spec 與 status。
- 遷移後的資源一律呈現為：識別欄位（例如 `id`、Server 的 `origin`）、`generation`、`spec`（desired 欄位），以及
  `status`（`observedGeneration`、`conditions[]`，以及所有 observed 與 derived 的事實）。非破壞性的 spec 寫入在
  寫入 store 後回應，收斂是非同步的：client 以 conditions 與 `observedGeneration` 判斷是否已實現。
- 寫入 spec 可以帶預期的 `generation`；不符時回 `409 conflict`，避免覆蓋別人的變更。
- 會造成破壞性變更的 spec 寫入，回應 `202 Accepted` 與產生的 Change Plan，而不是直接執行；請求帶 `approve=true`
  時 plan 隨請求核准（§5.4）。
- Change Plan 有自己的讀取、核准與拒絕 API，以及 Change Plan 政策的讀寫 API。
- action endpoint 只保留給沒有自然 desired state 的動作，例如測試連線、取消或重試 Workflow、要求立即觀察。
  為了方便，API 可以提供「寫入 spec 並產生 plan」的單一呼叫，但它的效果必須等同於寫入 spec。
- 既有資源遷移時，遷移前的欄位在同一個變更中移除（§4.4），不保留相容期間；這是破壞性的契約變更，依
  api-server 契約 [conventions](../../api-server/docs/development/api-contracts/api-server/conventions.md) 的
  Compatibility Notes 標示。

### 11.2 dashboard 與 CLI

- 呈現 desired 與 observed 的差異、conditions，以及 drift 和 adopt／reapply 的選項。
- 待核准的 Change Plan 有核准畫面，破壞性動作與預期影響必須清楚標示。發起破壞性變更的確認對話框同樣標示破壞性動作與
  預期影響，確認後以 `approve=true` 送出；plan 仍在等待時，畫面說明原因並帶 user 到核准畫面。
- CLI 提供相同的能力，一律經由 API。

## 12. 新增一種 resource 的檢查清單

已遷移的資源是可照著做的實作（路徑相對於 `api-server/`）：

- controller 框架：`internal/core/convergence`（`runtime.go` 的 runtime、lease 與 `KeysForChange`；Change Plan 在
  `change_plan.go`、`change_plan_service.go`）。
- 一個資源的多個欄位：`internal/core/provisioning/application/server_controller.go` 的 `serverField`。
- 整個資源一個 spec 的 controller：`internal/core/provisioning/application/provisioner_settings_controllers.go`
  （HTTP Proxy、Subnet DNS）、`internal/core/infrastructure/application/catalog_controller.go`（Zone）、
  `internal/core/sshkey/application/controller.go`。
- 有破壞性變更與 Change Plan 的資源：`internal/core/platform/application/platform_controller.go`。
- 由政策推導 desired、以 Workflow 收斂並依觀察 auto-correct 的資源：`internal/core/software/application/ensure_controller.go`
  （Node Exporter）。


- [ ] 列出每個欄位，並標明 desired、observed 或 derived（§3）。
- [ ] 確認沒有任何欄位屬於 swallow 永不擁有的事實（§3.4）。
- [ ] desired 欄位的寫入者唯一（API 或哪個上層資源）。
- [ ] observed 欄位標明來自哪個 provider interface，帶來源與觀察時間。
- [ ] 定義 spec 與 status 的形狀、`generation` 與 conditions（§4）。
- [ ] 依 §5.1 把每一種變更分類為破壞性或非破壞性；灰色地帶寫出理由。
- [ ] 定義哪些欄位（如果有）是 auto-correct，並寫出理由（§6.2）。
- [ ] 定義 hold 的情況（§6.4）。
- [ ] 需要的 provider capability 已在 provider interface 上宣告，缺少時回報 `capability_missing`（§8）。
- [ ] 跨文件的不變式在一個 transaction 內完成，沒有補償或修復 sweep（§10）。
- [ ] API 契約、glossary 與 dashboard 的呈現已依 §11 更新。
- [ ] 新的程式碼放在 core、adapter 或模組的哪一處已依 [core-and-extensions.md](core-and-extensions.md) §1 判斷。

## 13. 設計理由與相關文件

- 為什麼由 swallow 擁有 desired state、為什麼採混合收斂、為什麼 Temporal 只負責執行：
  decision 069。
- spec／status 的 API 形狀、auto-correct 的時機、第一次觀察即接管、Server 的 origin 與 tag 的所有權：
  decision 071。
- 被取代的 capability-first fallback：decision 069；
  仍然有效的「swallow 永不擁有」清單：decision 069。
- core、provider adapter 與擴充模組：[core-and-extensions.md](core-and-extensions.md)、
  [decision 070](../decisions/070-core-providers-and-extensions.md)。
- 目前的 Workflow 執行行為：[workflow-execution.md](workflow-execution.md)。
