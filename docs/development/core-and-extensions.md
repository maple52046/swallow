# Core、Provider Adapter 與擴充模組設計與規範

本文件定義 swallow 的**大尺度結構**：哪些東西是 core、外部系統如何以 provider adapter 接入、swallow 能管理的
東西如何以擴充模組加入，以及這三者之間的契約。所有新的外部系統、新平台、新 GPU 廠商與新軟體都必須遵守。

> **本文件不重述決策**：為什麼採 ports and adapters、為什麼把 Accelerator 獨立成一個維度、為什麼模組分三階段，
> 見 [decision 070](../decisions/070-core-providers-and-extensions.md)（core providers and extensions）。資源的所有權與收斂規則見
> [desired-state-model.md](desired-state-model.md)（[decision 069](../decisions/069-swallow-owns-desired-state.md)（swallow owns desired state））。

> **目標結構與現況**：本文件描述目標結構。現有程式碼仍有越過邊界的地方（§3.6），遷移在各自的計畫中進行；
> 新的程式碼必須依本文件放置，修改既有程式碼時不得讓越界的情況擴大。遷移完成前新增 Platform、Managed Software
> kind 或 GPU 廠商行為的允許做法，見 §3.6 的過渡期規則。

```mermaid
flowchart TB
    subgraph coreBox [swallow core]
        domain["Domain model: resources, desired and observed state, Change Plan"]
        wf["Workflow model and semantics, controllers"]
        ports["Provider interfaces and module contract"]
    end
    subgraph adapters [Provider adapters]
        maas["OS provisioning: MAAS"]
        temporal["Workflow executor: Temporal"]
        ansible["Host automation: Ansible"]
        mongo["Store: MongoDB"]
        prom["Metrics and alerts: Prometheus, Alertmanager"]
        bmc["BMC and hypervisor: Redfish, libvirt"]
        repo["Local Repository: Pulp"]
        directory["Directory: LDAP"]
    end
    subgraph mods [Extension modules]
        platformMods["Platform: Kubernetes, Slurm"]
        accelMods["Accelerator: AMD"]
        softwareMods["Software: Managed Software catalog"]
    end
    adapters -->|implement| ports
    mods -->|plug into| ports
```

---

## 1. 目的與適用範圍

- **讀者**：新增外部系統整合、Platform、GPU 廠商支援或 Managed Software，或判斷一段程式碼該放在哪裡的
  開發者與 AI agent，包括從團隊外部加入、在本 repository 共同開發模組的貢獻者。
- **判斷新程式碼的位置**：
  1. 它在說「swallow 能管理什麼」（某個平台、某個 GPU 廠商、某個軟體）→ 擴充模組（§4）。
  2. 它在說「怎麼和某個外部系統溝通」（某個產品的 API、狀態碼、ID 格式、錯誤）→ provider adapter（§3）。
  3. 兩者都不是 → core（§2）。
- 一段程式碼同時屬於兩類時，先拆開；例如「Slurm 需要 AMD GPU 的 GRES 設定」是 Platform 模組向 Accelerator
  模組要資料（§5.4），不是 core 的分支。

## 2. Core 的內容

core 只包含：

- 資源模型、desired 與 observed state、controller 框架、Change Plan（見 [desired-state-model.md](desired-state-model.md)）。
- Workflow 的模型與語意：Workflow／Job／Task、attempt、重試、取消、fencing、等待 user（目前的行為見
  [workflow-execution.md](workflow-execution.md)）。
- **開發原則：deployment 以宣告式定義開發，Workflow 是實際的執行者。** 一個 Workflow 是一份完整的執行計畫——
  Job、Task、依賴、重試粒度、完成行為、取消補償、目標與資源——engine 只依宣告執行，不認得任何 Workflow kind 或
  Task kind（[workflow-execution.md](workflow-execution.md) §12）。新增一種 deployment 只需要產生這份計畫與它需要
  的 handler，不修改 engine。
- 各類 provider interface 與模組契約。
- 身分與認證、Site 與 Integration 的登錄、監控關聯（把 metrics 接回 Server 的身分對應）。

core **不得**含有任何廠商、產品、平台或 GPU 廠商的名稱、型別、常數或知識，也不得依它們分支。

## 3. Provider interface 與 adapter

### 3.1 類別與目前的 adapter

| provider interface | 目前的 adapter | adapter 位置（api-server） | 註冊方式 |
| --- | --- | --- | --- |
| OS provisioning | MAAS | `internal/adapters/osprovisioning/maas` | Site 的 `provisioner` Integration |
| Workflow executor | Temporal | `internal/adapters/executor/temporalworkflow` | 安裝層級，由 composition root 選擇 |
| Host automation | Ansible（`ansible-runner`） | `internal/adapters/hostautomation/ansible`（ansible executor process 執行）；內容在 `api-server/modules/` | 安裝層級；內容來自 release 的 manifest |
| Store | MongoDB | `internal/adapters/store/mongodb`（各 context 的 repository 在 `<context>/`） | 安裝層級，由 composition root 選擇 |
| Metrics 與 alerts | Prometheus、Alertmanager | `internal/adapters/metrics/promstack` | Site 的 `metrics` Integration |
| BMC 與 hypervisor | Redfish、libvirt | `internal/adapters/bmc/redfish`、`internal/adapters/hypervisor/libvirt` | 依 Server（連線資料由 provisioner 提供，或以 Deployment Key 經 SSH 連到 Hypervisor） |
| Local Repository | Pulp 3 | `internal/adapters/localrepo/pulp`（port 在 `internal/core/localrepo/domain`） | Site 的 `repository` Integration，一個 Site 至多一個（[local-repository.md](local-repository.md)） |
| Directory | LDAP（安裝內建的 OpenLDAP） | `internal/adapters/directory/ldap`（port 在 `internal/core/access/domain`） | 安裝層級，由 composition root 依設定選擇；沒有設定時沒有 Directory（[identity-and-access.md](identity-and-access.md) §7） |

Platform 執行環境的即時讀取（Kubernetes API、slurmrestd）與 Docker Engine 的即時管理不是 core 的 provider
interface，而是 Platform 模組與 Software 模組提供的能力（§4）。

### 3.2 port 由 core 定義

- port 以 core 的詞彙表達：OS Provisioning State、Deploy Target、Machine、Node Role 等，不用任何產品的名稱或值。
- port 的方法與資料型別放在 core 的 domain 或 application 層；adapter 依賴 port，port 不依賴 adapter。
- 一個 port 可以由一個必要介面加上數個選用的 capability 介面組成（現有的 `OSProvisioningProvider` 與
  `ProviderCapabilities` 就是這種形狀）。

### 3.3 adapter 負責翻譯

- adapter 是 anti-corruption layer：廠商的狀態碼、ID 格式、錯誤、預設值與生命週期語意，在 adapter 內翻譯成
  core 的詞彙，不得越過 adapter。例如 MAAS 的 `Commissioning` 在 adapter 內對應為 `inspecting`；MAAS rack 的
  開機 port 與 chain URL 只存在 MAAS adapter。
- adapter 的錯誤分成暫時性、永久性與缺少能力三類回報，不把原始錯誤字串當成對外的訊息。
- adapter 只回報 observed state，永遠不寫 desired state（見 [desired-state-model.md](desired-state-model.md) §8）。

### 3.4 識別碼與 capability

- adapter 的識別碼（例如 provider kind `maas`）在 core 中只是不透明的資料，用來選擇 adapter。core 不得以
  `if kind == "maas"` 這類方式分支。
- 已持久化或已在 API 上的識別碼值維持不變，例如 `RunnerKind` 的 `maas` 與 provider kind 字串；遷移只改變 core
  對它的解讀方式，不需要資料遷移或契約變更。
- 每個 adapter 宣告自己的 capability；core 依 capability 決定行為，從不依 adapter 名稱決定。

### 3.5 註冊

- 需要連線設定的 adapter 以 [Integration](glossaries/terms/integration.md) 註冊到某個 Site；Integration 就是
  「某個 adapter 在某個 Site 的一筆註冊」。哪些 provider kind 可以扮演哪一種 Integration，由 adapter 的註冊
  提供，而不是寫死在 core 的對照表：每個 adapter 與 Platform 模組擁有自己的 provider kind 字串，composition root
  （`internal/app/modules.go` 的 `integrationProviders`）把它們收集成 Site 驗證 Integration 用的 `IntegrationProviders`。
  deployment 記錄的 platform Integration 以 Platform type 為 provider kind。
- store 與 Workflow executor 是安裝層級的 adapter，整個安裝只有一個，由 composition root 選擇。

### 3.6 現有的越界與過渡期規則

2026-11-02 盤點的結果。`api-server/tests/core_vendor_terms_test.go` 以每個檔案的基準數字
（`api-server/tests/testdata/core_vendor_terms.json`）守住 core 中的廠商詞彙，只能減少：

- **Workflow**：
  - Ansible 專屬的執行模型（playbook、playbook catalog、Ansible event、`ansible_host`）在 workflow 的 domain 與
    application。（`RunnerKind` 已依 port 命名，持久化的值 `ansible`、`maas` 不變；delivery 不再依它分支。）
  - domain 有 Temporal 的執行參照（`TemporalReference`）與 Mongo 的 `bson` struct tag，repository 直接 decode 成
    domain 型別。import 規則守住了 Temporal 與 Mongo 的 SDK，但它們的概念仍在 domain。
  - 以平台命名的 Workflow kind 常數與 `builtInWorkflowKinds`（`internal/core/workflow/domain/operation.go`）；
    Software 的 Workflow kind 已由模組宣告。
- **Platform 與 AMD**：平台與 AMD 專屬的模型與流程（GPU Operator、GPU driver、Device Metrics Exporter 與 Omnistat 的
  Platform 功能）位於 `internal/core/platform` 與 `internal/app`（§4）。哪些 GPU 是 AMD 的運算容量已由 AMD 模組的
  `accelerator` hook 判斷，core 經由 platform domain 的 `Accelerator` port 詢問。
- **Managed Software**：kind 常數（`internal/core/software/domain/software.go`）與產品常數（版本、port、
  Prometheus／Grafana 的驗證規則）仍在 `internal/core/software`；型錄、各 kind 的分支與 Docker Host Explorer 已在各
  Software 模組。
- **composition root**（`internal/app`，不在 ratchet 的範圍）：Platform 的 launcher 與組入（platform deployment、
  Slurm composition、Slurm 的 scale-in（`slurm_scaling_adapter.go`）、Kubernetes 的 Platform Grafana、Kubernetes 的
  Node Problem Detector（`kubernetes_node_problem_detector_adapter.go`）、GPU Operator、lifecycle 的 adapter）、Platform 功能的 exporter 清單
  （`exporter_inventory_adapter.go` 依 Omnistat 與 GPU Operator 的狀態列出 scrape target）、平台 Job 的顯示名稱（`workflow_plan.go` 的
  `workflowJobLabels`）、credential 的 provider kind（`modules.go` 的 `integrationProviders`）與結果類完成行為的
  class（`workflow_completions.go` 的 `completionClasses`）。
- **BMC 與 hypervisor**：server 的 port 以 Redfish、libvirt 命名，hypervisor 的 `virsh` 指令在 domain。
- **Metrics**：discovery 直接產生 Prometheus http_sd 與 Ansible inventory 的格式。
- **provisioning**：MAAS 的 subarch 正規化在 domain 與 application。

core 不 import 任何 adapter 或廠商 SDK，這一點已由 import 檢查守住；上面是詞彙與概念層面的越界。

**過渡期規則**：Platform 與 AMD 的 Workflow 組合、trusted vars 與 GPU 功能搬進模組之前，新增下列東西時只允許
放在這些位置，並在同一個 commit 把新的位置登錄到本節：

- **新的 Platform**：模組的三個 hook 與 dashboard 模組畫面（§4.1）是目標做法；另外允許 core 的 `PlatformType`
  常數、`operation.go` 的 Workflow kind 常數與 `builtInWorkflowKinds`、core `deploy_platform.go` 的 vars builder，以及
  上面列出的 `internal/app` 位置。完整的修改清單見 [platform-deployment.md](platform-deployment.md) §6.2。
- **新的 Managed Software kind**：程式放在模組內（§4.3），core 不加 kind 常數；模組外仍要登錄的地方（`compiledModules`、
  manifest、OpenAPI 的 Workflow kind，以及選用的 dashboard 專屬呈現）見 [software-deployment.md](software-deployment.md) §2，
  這些不是新的越界位置，不必登錄到本節。
- **GPU 廠商專屬的行為**（新的廠商，或既有廠商的新功能）：先經 Accelerator 模組的 hook（§4.2）；hook 表達不了時，先以中性的詞彙擴充 platform domain
  的 `Accelerator` port。仍需要專屬流程的 Platform 功能（如 AMD 的 GPU Operator），允許比照 AMD 放在 `internal/app`；
  放在 `internal/core/platform` 的部分以不含廠商名稱的詞彙寫，因為下一段的 ratchet 只允許為新名稱提高基準。

core 檔案的廠商詞彙數仍不得增加。新的平台或廠商名稱要寫進 core 時（例如 `PlatformType` 常數），把名稱加進
`coreVendorTerms`，並在同一個 commit 以 `UPDATE_VENDOR_BASELINE=1` 重寫基準；commit 說明列出基準因此上升的
檔案，其餘檔案的數字不得上升。

### 3.7 一致性測試

每個 port 都有一組 adapter 一致性測試，描述 core 對該 port 的期待（例如不支援的 capability 要怎麼回報、
暫時性錯誤要怎麼分類）。新的 adapter 必須通過同一組測試。

- **位置**：一致性測試放在定義該 port 的 domain 底下的 `<port>test` package（例如
  `internal/core/server/domain/bmcporttest`，`RedfishController` port 的測試）。它匯出 `Run(t, fixture, …)` 與一個
  fixture 介面：測試列出需要的情境，adapter 的測試以自己的假外部系統建出每個情境。它只用 core 的詞彙、只寫跟廠商
  無關的期待，只給測試 import；廠商自己的行為留在 adapter 的測試。
- **現況**：`bmcporttest` 是第一組；Redfish adapter 的每個 BMC Profile 各有一台假 BMC 跑它
  （[bmc-profiles.md](bmc-profiles.md)）。其他 port 還沒有，新增 adapter 或修改 port 時依同一個慣例補上。

## 4. 四種模組

### 4.1 Platform 模組

一種受管 runtime（目前是 Kubernetes 與 Slurm）。提供：

- Platform spec 的 schema、拓樸與 Node Role。
- 部署、uninstall 與 day-2 作業的 Job／Task 組合。
- 狀態讀回：membership、連線狀態、功能狀態（例如 GPU Operator State），以及執行環境的即時讀取。
- 需要向 Accelerator 模組取得的資料，以及要組入的 Software 模組。

### 4.2 Accelerator 模組

一個 GPU 廠商（目前是 AMD，之後是 NVIDIA），是與 Platform 分開的第二個維度。提供：

- GPU 分類（compute 或 display）與 Server Type 的判斷依據。
- driver 的處理與可用性驗收。
- 監控 exporter。
- 給 Platform 模組的 hook，例如 Slurm 的 GRES 設定、Kubernetes 的 GPU Operator。

### 4.3 Software 模組

單一軟體及其 variant 的安裝與卸載，也就是 [Managed Software](glossaries/terms/managed-software.md)。可以單獨
安裝在 Server 上，也可以由 Platform 模組以 Job 組入，或由 OS 部署組入（Node Exporter）（見
[software-deployment.md](software-deployment.md)）。

### 4.4 Validation 模組

不屬於任何 Platform、GPU 廠商或軟體的 [Validation Suite](glossaries/terms/validation-suite.md)（主機、多台之間的網路），
以及 user-defined suite 的執行器（[decision 081](../decisions/081-validation-suites-and-runs.md)（validation suites and
runs））。它不管理任何資源、沒有 spec，只宣告 suite、範本與判定它們的 playbook。任何一種模組都可以宣告自己領域的
suite（例如 Slurm 模組的 `slurm-acceptance`）；行為見 [validation.md](validation.md)。

## 5. 模組契約

### 5.1 manifest

每個模組以一份 manifest 宣告自己，內容包含：

- 種類（Platform、Accelerator、Software、Validation）、id、版本，以及**契約版本**。
- spec schema 與功能開關。
- Job／Task 範本（[Workflow Template](glossaries/terms/workflow-template.md)，`templates`）。
- 模組提供的 Validation Suite（`validations`）。
- host automation 的失敗 code 與它們的 Failure Class、remediation（`failureCodes`）。
- 狀態規則：如何從 observed 推導 conditions 與功能狀態。
- 需要的 provider capability。
- 部署要取得的 artifact（`artifacts`）：帶簽章金鑰的套件來源、帶 sha256 的檔案、container image 與固定版本的 Python
  套件，由 Site 選擇的來源提供（Site 的 Local Repository，或宣告的上游）；OS 套件來自 Site 或主機的 OS 套件來源，不由模組
  宣告。
- Platform 模組：相容的 Accelerator 模組；Software 模組：互斥或相依的其他軟體。

manifest 是資料；core 以讀取 manifest 的方式載入模組，契約版本不相容時拒絕載入。

契約 v1 的格式是 `modules/<種類>/<id>/module.json`，由模組的 root Go package 嵌入，composition root 為三個 process
組出同一個 registry（[decision 075](../decisions/075-module-contract-v1.md)（module contract v1）；欄位與寫法見
[module-authoring.md](module-authoring.md) §1.1）。v1 的 spec schema 是 core 與 dashboard 讀法相同的 JSON Schema 子集；
`artifacts` 屬於 v1，不由模組擁有：兩個模組可以宣告同一個來源或檔案，宣告不一致時 registry 建立失敗，process 拒絕啟動；
`templates`、`validations` 與 `failureCodes` 屬於 v1（[decision 081](../decisions/081-validation-suites-and-runs.md)）：範本
是資料，core 把它編譯成 Workflow 的計畫，受理時與其他計畫一樣驗證；suite 與失敗 code 和 Workflow kind 一樣由一個模組
擁有。範本目前只由 Validation Suite 使用，既有的部署組合仍由 `internal/app` 的 launcher 以 Go 產生（§3.6），之後再搬。
功能開關、狀態規則與模組之間的相容宣告尚未進入 v1；相容關係以 core 的 port 表達。

### 5.2 host automation 內容

host automation 內容（目前是 playbook）以「內容類型＋參照」宣告，由對應的 host automation adapter 執行。
manifest 本身不假設內容一定是 Ansible。內容仍受 release 的 allowlist 管控（目前是
`api-server/modules/manifest.json`），不得來自可變的資料庫內容。

**改套件的內容必須暫緩 OS 的自動套件維護**（[decision 073](../decisions/073-hold-os-package-maintenance-during-automation.md)（hold os package maintenance during automation））：

- 任何會安裝、移除或更新套件、或刷新套件索引的 playbook，第一個 play 以共用 role
  `package_maintenance_hold` 在所有目標上取得 hold（`hosts: all`、`gather_facts: false`），最後一個 play
  以 `tasks_from: release` 釋放。hold 只在執行期間停止 apt-daily／unattended-upgrades 與
  dnf-makecache／dnf-automatic 的 timer，不停用也不 mask，也不中斷已在執行的升級，而是等它完成（逾時則
  `[package_maintenance_busy]`）。
- hold 是有期限的租約：預設 TTL 3 小時，release 之後再保留 10 分鐘，讓同一個 Workflow 接續的 Task 仍在
  hold 之內。期限到了，由 transient systemd timer 啟動 hold 停掉的 timer，所以失敗、被取消或遺失的執行最晚
  在 TTL 後歸還主機；同一台主機上並行的 Task 各自持有租約。
- hold 同時寫入 swallow 擁有的 `/etc/apt/apt.conf.d/50swallow-lock-timeout`（`DPkg::Lock::Timeout`），讓
  `apt-get` 遇到 swallow 以外的人持有 lock 時等待而不是立即失敗。Ansible apt module 的 `lock_timeout` 只涵蓋
  python-apt 自己的 lock，不涵蓋它接著執行的 `apt-get` 與 `dpkg`。
- 每個套件 task（`apt`、`dnf`、`yum`、`package`、會刷新索引的 `apt_repository`、執行 `apt-get`／`dpkg` 的
  command）仍要 `register` + `until: ... is succeeded` + `retries`，以涵蓋 mirror 的暫時性錯誤。
- `internal/adapters/hostautomation/ansible/package_hold_playbook_test.go` 依 manifest 與 role 閉包強制以上規則。

撰寫 host automation 內容的實際做法（佈局、登錄、role 的解析、內容測試）見 [module-authoring.md](module-authoring.md)。

### 5.3 Go hook

- 只用於資料表達不了的邏輯，例如需要計算的 trusted variables 或 Platform 專屬的狀態解讀。
- 每個 hook 都要在模組中列出存在的理由；hook 清單是一致性測試的一部分（§9）。
- Go hook 編譯在 swallow 之內：第二階段的模組更新不能改變 Go hook，第三階段的外部套件不得附帶 Go hook（§10.2）。

### 5.4 模組之間的依賴

- Platform 模組透過 Accelerator 模組的 hook 取得 GPU 相關設定，不自己判斷 GPU 廠商。
- Platform 模組以 Job 組入 Software 模組，不巢狀啟動另一個 Workflow（與
  [software-deployment.md](software-deployment.md) 的規則相同）。
- 模組之間只經由契約互動，不 import 彼此的內部程式碼。

## 6. 與 desired-state 模型的關係

- Platform 是通用資源，它的 spec 由 Platform 模組的 schema 定義。
- controller 由 core 提供，在需要的地方呼叫模組的 hook，並只經由 provider interface 改變外部世界。
- 破壞性與非破壞性的分類（[desired-state-model.md](desired-state-model.md) §5）由模組為自己的 spec 變更宣告，core
  以此決定要直接收斂還是產生 Change Plan。目前由 Platform 模組的 `platform` hook（`Changes`）逐次列出並分類動作；
  改成 manifest 中的資料宣告，等第二種需要分類的資源出現時再定。

## 7. API 與 dashboard

- Platform API 是通用的，spec 由模組的 schema 定義。
- 第一方模組可以提供專屬的 dashboard 畫面；沒有專屬畫面的模組，由 dashboard 依 schema 產生通用的表單與詳情。
  schema 是 manifest 的 `spec`，由唯讀的 `GET /api/v1/modules` 提供（[module-authoring.md](module-authoring.md) §1.1）。
- API 與 UI 以 port 的概念呈現，不以 adapter 名稱作為使用者概念，例如呈現「provisioner」而不是「MAAS」。
  adapter 專屬的設定畫面（例如 MAAS Integration 的連線設定）是例外。

## 8. 支援矩陣與發行版

- 交付給客戶的是 core 加上一組驗證過的 adapter 與模組。
- 本節的發行版組裝與支援矩陣**尚未實作**：目前每個 build 編入全部模組，也沒有支援矩陣。
- **發行版組裝**：release 建置時依一份設定選擇要包含的模組，只複製被選入的模組目錄（加上 `shared/`），不改變
  目錄結構；執行時直接以這個模組根目錄作為 host automation 的內容根目錄，manifest 只登錄被選入模組的 playbook。
  每次執行只看得到該 playbook 所屬模組與 `shared/` 的 role。
- 每個 release 記錄一份支援矩陣：包含哪些 adapter 與模組、各自的版本，以及驗證過的組合（例如
  「Slurm 模組 × AMD 模組 × MAAS adapter」）。支援矩陣由發行版組裝的同一份設定產生，不另外手寫。
- 沒有列在支援矩陣中的組合不得對客戶宣稱支援。

## 9. 一致性測試

模組演進第一階段（§10.1）不偏離「可抽換、可外掛」形狀的守門機制：

- 每個 port 一組 adapter 一致性測試（§3.7）。
- 每個 repository 內的模組必須能只靠 manifest 與 host automation 內容載入；Go hook 以清單管理，清單之外的
  模組專屬 Go 程式碼視為違規。
- core 的套件不得 import adapter、模組或廠商 SDK，adapter 與模組也不得互相 import；由 `api-server` 的 import
  檢查守住（規則見 `api-server/docs/development/architecture-spec.md` 的 Layout，與 component 的 Clean
  Architecture 分層檢查是同一個測試）。

## 10. 演進階段與共同開發

本節的「第一階段」到「第三階段」是模組演進的階段，與 [desired-state-model.md](desired-state-model.md) §4.4
資源遷移的「遷移第一段」「遷移第二段」無關。

### 10.1 第一階段：在本 repository 共同開發

團隊外部的開發者會加入本 repository，與團隊一起開發模組；他們不是依契約在 repository 之外獨立開發、獨立擁有模組。
第一階段因此要讓貢獻者不必先理解整個 core，就能安全地新增或修改一個模組：

- **一個模組一個目錄**：manifest、host automation 內容與 Go hook 放在同一個目錄
  `api-server/modules/<種類>/<id>/`，跨模組共用的內容放在 `api-server/modules/shared/`（登錄於
  [codebase-structure.md](codebase-structure.md)）。這個目錄本身就是模組的套件格式，第一階段不另外定義套件。
- **負責人**：每個模組目錄在 `.github/CODEOWNERS` 登錄負責人，review 依此分派；core、adapter 與共用的 role
  也各有負責人。目前全部是同一人，`internal/app` 的測試檢查每個編入的模組都有一行。
- **模組撰寫指南**：說明一個模組可以做什麼、不可以做什麼、如何測試與提交，見
  [module-authoring.md](module-authoring.md)；涵蓋 Module Manifest、Go hook、HTTP 路由、dashboard 的畫面與 host
  automation 內容。公開的 `CONTRIBUTING.md` 連到它。
- **守門機制**：§9 的一致性測試與 import 檢查，讓越界在 `go test ./...` 中失敗，而不是靠 review 才發現（repository 沒有 CI，送出前手動執行）。
- **契約版本**：manifest 從第一天就帶契約版本，core 拒絕載入不支援的版本；相容性檢查等其他機制留給第二階段。
- **發行版組裝**：release 建置時依一份設定選擇模組，支援矩陣由同一份設定產生（§8）。尚未實作：目前每個 build
  編入全部模組。

加入第三種 Platform 不是進入下一階段的條件，而是重新檢視模組契約是否夠通用的時機。

### 10.2 之後的階段（只記錄設計）

| 階段 | 內容 | 啟動條件 |
| --- | --- | --- |
| 第二階段 | 在一個安裝上管理模組生命週期：單獨啟用、停用或更新某個模組（不必升級 swallow）、core 與模組版本的相容檢查、模組的離線更新包。更新只涵蓋資料與 host automation 內容，Go hook 的變更仍需要升級 swallow | 客戶需要的模組組合或更新節奏和 swallow 的 release 不同 |
| 第三階段 | 模組由本專案以外的人獨立擁有：簽章與信任、套件不得附帶 Go hook、獨立 process 的 hook（webhook 或 gRPC） | 有本專案以外的人需要獨立於 swallow 的 release，自行開發並發佈模組 |

進入下一階段前，要先依本文件更新設計，並視需要更新 decision 070（模組的演進階段）。

## 11. 檢查清單

### 11.1 新增一個 adapter

- [ ] 它實作的 port 已存在；需要新的 port 時，先以 core 的詞彙定義 port。
- [ ] 廠商的詞彙、狀態碼、ID 格式與錯誤都在 adapter 內翻譯（§3.3）。
- [ ] capability 已宣告，core 不依 adapter 名稱分支（§3.4）。
- [ ] 註冊方式已決定：Site 的 Integration，或安裝層級（§3.5）。
- [ ] 通過該 port 的一致性測試（§3.7）。
- [ ] 支援矩陣已更新（§8；發行版組裝實作後適用）。

目前要改的地方（路徑相對於 `api-server/`，標 ✗ 的沒有測試保護）：

- adapter 放在 `internal/adapters/<port>/<adapter>/`，匯出它的 provider kind 常數；import 規則由
  `tests/layout_test.go` 檢查。
- `internal/app/modules.go` 的 `integrationProviders` 登錄 provider kind；provisioner 另在 `bootChainRenderers`
  登錄 Boot ISO 的 chain renderer。
- ✗ OpenAPI `areas/sites.yaml` 的 Integration `providerKind` enum（建立 request 與 Integration schema 兩處），以及
  dashboard 的 Integration 建立選項（`CreateIntegrationDialog.tsx`）與 provider 專屬的設定與憑證說明
  （`integrationSettings.ts`、`credentialGuidance.ts`）。
- ✗ provisioner：composition root 目前直接以 `maas.NewProviderFactory` 建立 provider factory（`internal/app` 的
  `api.go`、`worker.go`、`ansible_executor.go`、`deployment_key.go`、`platform_worker.go`）。第二個 provisioner adapter
  要先有依 Integration 的 provider kind 選擇 adapter 的 factory。

### 11.2 新增一個模組

- [ ] 種類已決定：Platform、Accelerator 或 Software（§4）。
- [ ] manifest 已撰寫，包含契約版本（§5.1）。
- [ ] host automation 內容以內容類型與參照宣告，並列在 release 的 allowlist（§5.2）。
- [ ] 每個 Go hook 都寫出理由（§5.3）。
- [ ] 對其他模組的依賴只經由契約（§5.4）。
- [ ] spec 欄位的所有權與破壞性分類已依 [desired-state-model.md](desired-state-model.md) 宣告（§6；Platform 模組以 `platform` hook 宣告，Software 模組在 Managed Software 遷移前不適用）。
- [ ] dashboard 的呈現已決定：專屬畫面登錄在 dashboard 的模組 registry，或依 manifest 的 `spec` 產生（§7、
  [模組撰寫指南](module-authoring.md) §1.2）。
- [ ] 模組目錄已在 `.github/CODEOWNERS` 登錄負責人，並依[模組撰寫指南](module-authoring.md)提交（§10.1）。
- [ ] 支援矩陣已更新（§8；發行版組裝實作後適用）。

## 12. 設計理由與相關文件

- 為什麼採 ports and adapters、三種模組與三個階段：[decision 070](../decisions/070-core-providers-and-extensions.md)。
- 模組放在 `api-server/modules/<種類>/<id>/` 的理由：Go hook 必須編進 `swallow-api`，放在 `api-server` 的 Go
  module 內，一個模組才能是一個目錄，CODEOWNERS 一行就能指定負責人。考慮過的替代方案：
  - repository 頂層的 `modules/`：看起來最獨立，但 Go hook 不在 `api-server` 的 Go module 內，只能把 hook 拆到
    `api-server/internal/modules`（一個模組分在兩處），或另開 Go module 並以 `go.work` 連接；模組也只服務
    api-server，放在頂層會讓人誤以為跨 component 共用。
  - 保留 `api-server/automation/` 並依模組分子目錄：改動最小，但一個模組永遠分在兩處，而且把「模組」和
    「host automation 的內容」混在一起。
  - Go hook 不在 `internal/` 之下，Go 不會阻止外部 import；由 §9 的 import 檢查守住。
- 資源的所有權與收斂：[desired-state-model.md](desired-state-model.md)、decision 069。
- 現行的 Platform 與 Managed Software 設計：[platform-deployment.md](platform-deployment.md)、
  [software-deployment.md](software-deployment.md)。
- 在模組中撰寫 host automation 內容：[module-authoring.md](module-authoring.md)。
- glossary：[Provider Interface](glossaries/terms/provider-interface.md)、
  [Provider Adapter](glossaries/terms/provider-adapter.md)、[Extension Module](glossaries/terms/extension-module.md)、
  [Platform Module](glossaries/terms/platform-module.md)、[Accelerator Module](glossaries/terms/accelerator-module.md)、
  [Software Module](glossaries/terms/software-module.md)、
  [Module Manifest](glossaries/terms/module-manifest.md)、[Module Package](glossaries/terms/module-package.md)、
  [Support Matrix](glossaries/terms/support-matrix.md)。
