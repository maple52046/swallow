# Platform

[English](../../../docs/en/guides/platforms.md) · [文件首頁](../README.md)

Platform 是由 swallow 佈署的 Kubernetes 或 Slurm runtime。swallow 不會註冊任意
既有 runtime，也不會把自己稱為 Platform。

![Platform deployment wizard](../../assets/platform-deployment-wizard.png)

## 佈署前

- Target Servers 屬於同一個 Site，且為 `ready` 或 `deployed`；`ready` 的 Server 會先佈署 OS（OS 準備步驟）。
- Server lock 與 active conflicting Workflow 已清除。
- Site automation、SSH known hosts、credentials、worker 與 Ansible executor ready。
- 選擇的 topology 符合 minimum resource requirement。
- 選擇的 Slurm topology 所需 shared state／workload storage 已可用。

送出 request 時 wizard 會重新驗證 current eligibility。

開啟 **Deploy platform** 後，先從 runtime catalog 選擇 Kubernetes 或 Slurm，再進入各自的
deployment workspace。兩者只共用 Server discovery 與 OS provisioning controls；steps、
validation、features 與 review 仍依 Platform 類型設計。Optional capability 使用 Switch，
topology 與 implementation mode 使用明確的 radio choice，Slurm node roles 則可各自複選。

送出 wizard 會建立 Platform，並把安裝記成由你核准的 [Change Plan](workflows.md#change-plans)，
所以安裝會立即開始，wizard 會開啟新的 Platform。[安全開關](workflows.md#change-plans)打開時，安裝改在
**Change Plans** 等待，wizard 會開啟該頁並說明原因。安裝開始前 Platform 顯示 **Planned**；刪除這個狀態的
Platform 會撤回 plan，不會動到任何主機。

## 時鐘檢查

platform 的安裝 step（**Install k0s Platform** 或 **Install Slurm Platform**）在安裝任何東西前，會先
檢查每個節點的時鐘。它不更改任何設定；
時間在 OS 佈署時就設定好了（見[時間同步](os-provisioning.md#時間同步)）。節點的時鐘未同步、
swallow 主機的 NTP 服務沒有回應它，或與該服務相差超過一秒時，就不通過檢查。

Features 步驟的 **Require synchronized clocks** Switch 預設開啟。此時只要有節點未通過檢查，所有節點的
安裝 step 都會停止，step 的輸出會列出這些節點。Slurm 需要這個檢查：時鐘不一致的節點之間，MUNGE 會拒絕 credential。
關閉 Switch 則只回報這些節點，佈署繼續進行。


## Kubernetes

選擇 supported topology，指派 control-plane 與 worker role。Workspace 預設為
**Multi-node (non-HA)**；**High availability** 需要至少三個且為奇數的 control plane，以及一個未使用的
API virtual IP。Standalone deployment 仍是一個 Kubernetes Platform。Provider／image combination 支援時，deployment
也可要求 ephemeral OS target。

佈署完成後，Platform detail 會提供 live Kubernetes explorer：

- Namespace 與 application。
- Pod、log 與 related resource。
- YAML apply。
- Node cordon state。

開啟 Kubernetes Platform 後，使用 **Applications**、**Namespaces** 與
**Cluster** 分頁：

- **Applications** 會列出 Deployment、DaemonSet、StatefulSet 與 bare Pod。可依
  namespace 篩選；Deployment 與 StatefulSet 可 scale；Deployment、DaemonSet 與
  StatefulSet 可 restart；也可讀取第一個 Pod 的 bounded log snapshot，或刪除
  workload。**Apply YAML** 可先執行 server-side dry run，再套用一個或多個 object。
- **Namespaces** 可建立與刪除 namespace；system namespace 會標示出來且不能刪除。
- **Cluster** 顯示 version、readiness、schedulable GPU resource，以及每個 node
  對應的 Server。**Cordon** 會阻止新工作排入 node；**Uncordon** 讓它恢復可排程。
  兩者都不會 drain 既有 Pod。

這些 view 會 live query Kubernetes API，不會在 swallow 建立 in-cluster state
的 durable copy。Cluster 頁籤也會顯示每個節點提供的 AMD GPU。

### 叢集 credential

Kubernetes Platform 的部署會為叢集記下兩個 credential，swallow 都不會顯示。Membership sync
與這些 view 的所有讀取都使用唯讀 token，它無法讀取 Secret。你在這裡做的變更（cordon、namespace
與 workload 的變更、刪除 Pod，以及 **Apply YAML**，含 dry run）與 Secret 清單，則使用另一個
cluster-admin token，而且只在 admin 要求時使用。

在 swallow 分開這兩者之前最後一次部署的 Platform，讀寫仍共用一個 cluster-admin token；它的
Overview 會在 **Cluster access** 說明：*Cluster credentials are not separated yet*。Explorer 照常運作。
該 Platform 下一次成功的部署 Workflow 會把那個 token 收窄為唯讀，並記下另一個 cluster-admin token。
若部署在收窄 token 之後失敗，變更會被拒絕，直到部署成功；讀取不受影響。

### AMD GPU Operator

Kubernetes workspace 的 **Features** 步驟可以在佈署 Platform 時一併安裝 AMD GPU Operator。
選取的 workload 節點有 AMD GPU 時，**AMD GPU Operator** 預設開啟，並開啟 **Device Metrics Exporter**
作為 Platform 的 GPU 監控；關掉它就不安裝。一旦調整過這個 Switch 或任何選項，之後再更換選取的 Server
也會保留你的選擇；在那之前它跟著選取的 Server 走，沒有 workload 節點有 AMD GPU 時就關閉。開啟時會展開選項：

- **Allocation mode**：**Device Plugin**（Pod 以 `amd.com/gpu` 請求 GPU）或 **DRA**
  （Pod 透過 ResourceClaim 取得 GPU，需要 Kubernetes 1.34 以上）。
- **GPU Operator version**，選 DRA 時另有 **DRA driver version**，都來自 swallow 驗證過的版本。
- Device Plugin 的 **Resource naming**、**Node Labeller**（開啟）與 **Device Metrics Exporter**（開啟）。

**Review** 步驟會列出 operator 的版本與 allocation mode、resource naming（或 DRA driver）、Node Labeller
是否開啟，以及它的 **GPU monitoring**。

不需要挑選節點。operator 附帶的 Node Feature Discovery 會找出所有有支援 AMD GPU 的節點（實體 GPU 或
SR-IOV VF），operator 全部納管；之後加入叢集的節點，會在下一次調整 operator 時納入。

operator 使用 OS image 內建的 GPU driver，請選擇含 `amdgpu` driver 的 image。若 image 開機時不載入
`amdgpu`（部分 Instinct 與 SR-IOV image 會刻意 blacklist），swallow 會在每個納管節點載入它，並在每次重開機、
SSH 起來之後再載入一次，Kubernetes 會等它載入後才啟動。所有納管節點都提供
GPU 之後，佈署才算成功。選取的 workload 節點都沒有 AMD GPU 時，Switch 會停用並顯示
文字原因。

佈署完成後，Platform Overview 的 **AMD GPU Operator** 區塊會顯示狀態與設定，並提供
**Install**、**Configure** 與 **Uninstall**。**Install** 從與 workspace 相同的選項開始，Device Metrics Exporter
開啟；**Configure** 從 operator 目前的設定開始。安裝會直接開始；調整或卸載運作中的 operator 會讓
GPU workload 重啟，所以是一份 Change Plan：確認對話框就核准它、變更立即開始，除非安全開關讓它在
**Change Plans** 等待。仍有 Pod 使用 AMD GPU 時，切換 Device Plugin
與 DRA 或卸載都會被拒絕，請先停止那些工作。卸載 operator 不會影響 Platform 本身。swallow 不會
接管手動安裝的 operator。

開啟 **Device Metrics Exporter** 時，operator 在每個 GPU 節點的 host network 上以 port 5001 執行 AMD 的 exporter，
port 與指標名稱都和 swallow 管理的其他 Device Metrics Exporter 相同。Site 的 Prometheus 收集它，Platform Grafana 也會
加上它的 GPU dashboards。已經裝了 AMD standalone exporter 套件的 GPU 節點會被拒絕，因為兩者都需要這個 port。

### Platform Grafana

Kubernetes workspace 的 **Features** step 也有 **Platform Grafana** 開關，預設開啟，CPU-only 的 Platform 也一樣：
叢集內的唯讀 Grafana，以每個 workload 節點的 port 30300 開放（見[監控](monitoring.md#platform-自己的-grafana)）。

### Node Problem Detector

**Features** step 也有 **Node Problem Detector** 開關，預設關閉。它不需要 GPU，CPU-only 的 Platform 也能用。
開啟時，Kubernetes 的 Node Problem Detector 在每個節點上執行（有問題的節點也一樣），把 kernel 與檔案系統的問題
（例如 kernel deadlock 或唯讀的檔案系統）回報成 node condition（`KernelDeadlock`、`XfsShutdown`、
`CperHardwareErrorFatal`、`ReadonlyFilesystem`），叢集裡作用在 node condition 上的元件就看得到它們。**Review**
step 把它列在 **Monitoring** 之下。

佈署會確認 detector 在每個節點上執行並回報。已經回報問題的節點不會讓佈署失敗：Workflow 的
`install-node-problem-detector` Task 會逐一列出這些節點與 condition、它的 status、reason 與 message。node condition
不會改變 Server 在 swallow 的 health，Site 的 Prometheus 也不收集 detector。

Platform 的 [AMD GPU Operator](#amd-gpu-operator) 執行 **Device Metrics Exporter** 時，detector 也會檢查 operator
納管節點的 AMD GPU。這些節點多回報四個 condition：`AMDGPUHardwareAssertionHwa` 與 `AMDGPUDeviceInternalError`
回報致命的 in-band RAS 錯誤，`AMDGPUUncorrectableEccError` 回報 uncorrectable ECC 錯誤，這三個每 30 秒從 exporter
讀取，exporter 連不上時為 `Unknown`；`AMDGPUKernelCrash` 回報 kernel log 裡 `amdgpu` 的 page fault、hang、reset 或
RAS 錯誤。GPU Operator 的 Workflow 會安裝這些檢查，exporter、operator 或 detector 關閉時再把它們移除。

Platform 的 **Cluster** 分頁在 **Conditions** 欄顯示 detector 在每個節點設下的 condition，內容是最近一次 membership
sync 的結果；其他元件設的 condition（例如 kubelet 或 k0s 自己的）不會列出。有問題時列出問題（detector 的 condition 為
`True` 表示問題存在），否則顯示有幾個 `Unknown`，再否則顯示 **No problems**；沒有 detector condition 的節點顯示
**None reported**。**Details** 列出每個 condition 的 status、reason、
message 與起始時間。CLI 在成員 Server 的 `status.membership.conditions` 顯示它們
（`swallow servers list --platform <platformId> -o yaml`）。

佈署完成後，Platform **Configuration** 分頁的 **Node Problem Detector** 區塊可以開啟或關閉它。開啟會立即重新佈署
Platform，節點與 workload 照常運作。關閉是一份 Change Plan，因為作用在 node condition 上的元件之後就看不到節點的問題：
detector 與它設下的 condition 會從每個節點移除。確認對話框就核准它、變更立即開始，除非安全開關讓它在
**Change Plans** 等待。CLI 以 `swallow platforms node-problem-detector enable` 與 `disable` 做同樣的事。swallow 不會
接管手動安裝的 Node Problem Detector。

開關下方的 **Custom rules** 列出為這個 Platform 寫的檢查，detector 會在內建檢查之外執行它們；每條規則設下自己的
node condition，節點正常時為 `False`。**Add rule** 會詢問規則的名稱、種類（**Script** 執行你寫的腳本，**Log pattern**
比對 kernel log、journald 或檔案的內容）、執行的位置（每個節點，或只在 GPU Operator 的 AMD GPU 檢查涵蓋的 GPU 節點）、
以 JSON 寫的 detector monitor 設定，以及腳本規則的腳本。規則不能取代內建檢查，也不能沿用它的 condition 類型。detector
執行中時儲存，會不經 Change Plan 重新佈署它：它的 pod 會重啟，新的 condition 隨之出現；移除規則也會移除它設下的
condition。detector 關閉時，規則會保留到它再開啟。CLI 以 `swallow platforms node-problem-detector enable --npd-rules-file`
取代它們。

腳本規則的腳本以 root 身分在節點上的 privileged container 裡執行，所以只有 Platform 所屬 Pool 的 owner 或 admin
可以修改規則。Pool 的每個成員都讀得到它們，不要在裡面放機密。規則是 Platform spec 的一部分：重新佈署會保留它們，
直接在叢集裡修改的規則會被取代。

### Auto Node Remediation

detector 與 GPU Operator 的 **Device Metrics Exporter** 都開啟時，節點的某個 AMD GPU condition 變成 `True`，
AMD GPU Operator 會自行修復該節點：taint 節點、drain 它的 workload、重開機、在它的 GPU 上執行 AMD 的 RVS
`gst_single` 測試，測試通過且 condition 解除後讓節點恢復服務。同一個節點 15 分鐘內最多修復 3 次；下面的
remediation mapping 可以依 condition 改變這些步驟與上限。operator 在 swallow 的 Workflow 與 Change Plan
之外做這些事：swallow 不啟動也不記錄修復，Server 在 swallow 的 health 也不會改變。一直修不好的節點會維持
停止服務，等人處理。

exporter 與 detector 都開啟時，它預設開啟。**AMD GPU Operator** 區塊會顯示它，**Configure** 對話框有
**Auto Node Remediation** 開關；關掉後會維持關閉，直到你再打開。因為 operator 之後會自行讓節點停止服務，
remediation 開始或停止都是一份 Change Plan，不論是哪個變更造成的：這個開關，或開關 exporter、detector、
operator。做這個變更的對話框會說明這件事，確認就核准這份 plan；CLI 的 `--approve` 也一樣。

- Platform 的節點從 RAM 執行時，修復會跳過重開機，因為重開機會讓節點失去 OS；區塊會顯示
  **without the reboot step**。
- 透過 SR-IOV virtual function 使用 AMD GPU 的節點無法修復。只有 operator 的 Workflow 能判斷哪些節點如此，
  所以它找到這種節點時會讓 remediation 維持關閉，區塊接著顯示 **Off** 與它找到的 Server。在這種 Platform 上
  透過 API 或 `gpu-operator set` 檔案設定 `autoNodeRemediation: true`，會提出一份 Change Plan，它的 Workflow
  接著以 `auto_node_remediation_unsupported` 失敗。叢集不會改變，但 operator 之後會顯示為失敗，Site 的 Prometheus
  也不再收集它的 exporter，Platform Grafana 的 GPU dashboard 因此沒有新資料。要恢復，把 `autoNodeRemediation`
  設為 `false`：這份 Change Plan 的 Workflow 會成功，收集隨之恢復。再次移除這個設定不會啟動 Workflow，operator
  會維持失敗。
- remediation 開啟時，若叢集裡執行著另一套 Argo Workflows，GPU Operator 的變更會失敗；swallow 不接管也不移除
  它。仍有修復在執行時，關閉 remediation 或卸載 operator 會被拒絕，因為節點會一直停在 drain 狀態；等修復結束
  再重試。

設定下方的 **Remediation mappings** 可以改變 operator 修復某個 condition 所回報節點的方式，或讓另一個
condition（例如 custom rule 的）也啟動修復。**Add mapping** 會詢問 **Node condition**，並提供 **Skip the reboot**、
**Wait for a person**（drain 之後，修復會等到有人為節點加上 label
`operator.amd.com/gpu-force-resume-workflow=true`）、修復開始時所記錄 node event 的 **Notification message**、
每個時間窗允許的次數，以及 **RVS test recipe**、它的 iterations 與 timeout。為四個 AMD GPU condition 之一寫的
mapping 會取代它內建的修復方式。remediation 關閉時 mapping 會保留。remediation 執行中修改它們是一份 Change Plan，
因為 operator 之後會用不同方式修復節點；已經在執行的修復沿用它開始時的 mapping。只有 Platform 所屬 Pool 的
owner 或 admin 可以修改。CLI 以 `swallow platforms gpu-operator set` 檔案裡的 `gpuOperator.remediationMappings`
設定它們。

## Slurm

Slurm workspace 可獨立指派 controller、compute 與 login roles，並依 topology 與 feature
決定 state-server 與 workload storage responsibility。Features step 分別以 Switch 啟用
shared workload storage、container runtime、作業監控（預設 Omnistat，也可選 AMD Device Metrics Exporter 或不安裝）
與 Platform Grafana（預設開啟，見[監控](monitoring.md#platform-自己的-grafana)）；符合條件的 compute node 會自動
包含 AMD GPU GRES，不提供沒有實際語意的開關。

GPU node 的主機只需要 amdgpu driver：節點加入前，swallow 檢查 driver 回報的 GPU 與它們的健康狀態（AMD SMI）；主機上的
HIP 測試只記錄結果，因為主機的 ROCm 不一定涵蓋這張 GPU。安裝 Slurm 與選擇的功能之後，部署會執行 `slurm-acceptance`
[Validation Suite](validation.md) 作為閘門（**Validate Slurm** Job）：每台節點都能執行 step、job 能共用節點、開啟時的
container 與 MPI，以及每台 GPU node 透過 Slurm 執行的 GPU job；節點有 container runtime 時，同一個 job 也在 AMD 的 ROCm
container image 內測試 GPU。image 由節點自己拉取；連不到 registry 時，容器測試帶警告跳過，部署照常繼續。失敗的 GPU
node 會被 drain，沒有通過的 check 會讓部署帶著原因停下；修正後重試這個 Job。GRES type 預設是 GPU 架構（例如
`gfx942`）。在 **Advanced settings** 可以指定既有 job script 使用的 GRES type（例如 `mi308x_vf`），以及
amdgpu driver module option。swallow 已會套用節點 GPU topology 需要的選項（例如在 ROCm 結束時會 crash 的
情況下加上 `pcie_p2p=0`），所以大多數部署可以留空。這些選項要等 driver 載入後才看得出來，swallow 會原地重新載入
driver、不重開機，所以 RAM（ephemeral）部署也適用；自己指定的選項在第一次載入就生效。option 名稱打錯時，部署會
立刻失敗並提示最接近的正確名稱。

從 **Platforms → Settings** 設定 system-wide Slurm deployment requirement。
啟用 policy 後，設定每個選取的 Slurm node 必須提供的最低 **CPU cores**、
**Memory GiB** 與 **Storage GB**。啟用時三個值都必填；停用則移除這個 floor。
Deploy wizard 會說明無法選擇某個 Server 的原因，並在送出時重新檢查 policy。

Requirement 是 hardware eligibility floor，不會保留 resource、不表示 Slurm
scheduler capacity，也不保證 OS image 能放進 ephemeral root filesystem。

Platform detail 透過 Platform API 讀取 live Slurm state，並把 node 關聯回 Server ID。

### 節點群組與 partition

Slurm Platform 的節點分成節點群組，compute 群組再組成 partition。部署精靈的 **Groups & Partitions** 步驟建議
`controller` 群組、`login` 群組，以及每種 GPU 型號一個 compute 群組（例如 `mi300x`，預期每台 8 張 GPU），每個 compute
群組各有一個 partition；你可以改名、為每個群組選 Deployment Template、調整時間上限、選擇預設 partition，或加上涵蓋所有
compute 群組的 partition `all`。由 swallow 安裝 OS 時，沒有 template 的群組會從 OS 設定產生一份，以 Platform 與群組命名，
之後加入的節點就以同樣方式安裝。

已部署的 Platform 在 **Groups & partitions** 分頁顯示 spec 的 partition 與群組，下面是 Slurm 回報的即時 partition。
Platform 所屬 Pool 的 owner 或 admin 可以：

- **Add nodes**：把 Server 加入 compute 群組。每台新 Server 從群組的 template 安裝（已部署的保留它的 OS）、加入叢集，並
  單獨驗證；其他節點的工作照常，也不會重新安裝。只有新節點安裝 container runtime 與監控 exporter，Platform 的 Grafana
  照常運作，Platform 維持 Active：加入節點期間，Platforms 列表與 Platform 頁面在 Active 旁顯示 **Scaling out**（移除節點
  時是 **Scaling in**），變更沒有成功時顯示 **Scaling out failed**。低於 template 最低硬體的 Server 會被拒絕並說明差多少。由 swallow 安裝 OS 時，
  **Choose the new nodes' network** 讓每台新節點選擇介面與 subnet，template 部署 static 位址時也選擇位址；其餘設定來自
  template。
- **Remove**：移除 compute node。swallow 先 drain，最多等 drain 逾時讓工作結束（可選擇逾時就取消工作），叢集重新設定
  為不含它，移除 Slurm、共享檔案系統的掛載與 GPU、監控設定，需要時釋放 Server。最後一台 compute node 不能移除，要移除
  就刪除 Platform。機器壞掉的節點勾選 **Cancel jobs still running at the timeout** 也能移除：swallow 從 controller drain
  它，工作無法結束時把它設為 DOWN，連不到的節點跳過清理（Workflow 記成 warning），移除照常完成。
- **Rescan**：掉卡後重新偵測節點的 GPU，讓 Slurm 分配節點現有的 GPU。
- **Add compute group**，或調整群組的 template 與每台預期的 GPU 數。GPU 少於群組預期的節點會標上 `gpu_degraded`、排到
  最後才使用，而不是讓部署失敗；分頁會顯示例如「7 of 8 GPUs」。
- **Add partition**，調整 partition 的群組、是否預設、時間上限、每顆 CPU 的記憶體、共用方式與允許的 Unix 群組，或移除
  沒有工作的 partition。

controller 與 login node 不能增減：分頁會說明原因，因為移動叢集的 control plane 也要移動它的 state 與共享儲存。每台節點
都有代表 GPU 型號與群組的 Slurm feature，job 可用 `--constraint` 指定。CLI 以 `swallow platforms nodes`、`groups` 與
`partitions` 做相同的事。

已部署且有 Omnistat 的 Slurm Platform，**Monitoring** 分頁在 **Omnistat** 底下列出 Omnistat 的 GPU hardware counters，
旁邊的開關不經 Change Plan 開啟或關閉它們；swallow 在每台 compute node 重新設定 Omnistat，Platform 維持 active（見
[Slurm 的 GPU 與作業監控](monitoring.md#slurm-的-gpu-與作業監控)）。

## Platform runtime workspace

開啟 `/platforms/<id>` 會保留目前 Site，並重新導向 Platform 的 **Overview**。header 下方的每個分頁
（名稱旁附圖示，與 Server 詳細頁相同）都有自己的 URL，因此 refresh、瀏覽器歷史與分享 URL 都會保留
目前分頁；方向鍵可在分頁之間移動。

- **Overview** 採 summary-first：顯示 lifecycle、topology、member matching、已套用 generation、
  sync freshness、runtime access，以及 Platform module 提供的 capabilities；不再重複完整的 OS、
  network、driver 或 node 設定。
- **Configuration** 顯示已套用的 specification、desired generation 與 drift、Conditions、member
  roles、OS preparation、Integration、module settings 與 accelerator contributions。除了已有支援
  Workflow 的 module action（例如 AMD GPU Operator 管理與 Node Problem Detector 開關）與 Pool 之外，這一頁是唯讀的：**Platform details**
  顯示 Platform 所屬的 Pool（它的 Server 不在任何 Pool 或分屬不同 Pool 時是 N/A），admin 以旁邊的鉛筆按鈕把
  Platform 連同所有 Server 搬到另一個 Pool。搬動時每台 Server 保留原本的 Zone，誰能使用它們立即改變；主機與 Platform
  本身不受影響。這是 Platform 的 Server 換 Pool 的唯一方式。
- **Monitoring** 連到 Swallow usage charts、Platform Grafana、其他 Monitoring Links，以及 Omnistat
  或 GPU 監控元件記錄的狀態與 Workflow；不在頁面內嵌 dashboard。
- **Activity** 依新到舊列出此 Platform 的 Workflows。頁碼屬於 URL；每頁可選 5、10、15 或 20 筆。
- Kubernetes 增加 **Applications**、**Namespaces** 與 **Cluster**；Slurm 增加 **Nodes**
  （login access、controllers 與 compute nodes）及 **Groups & partitions**（見[節點群組與 partition](#節點群組與-partition)）。

lifecycle 正在變更或失敗時，主要入口是 **View workflow** 或 **Review workflow**；等待核准的
Change Plan 連到 **Change Plans**。Active 且有自己 Grafana 的 Platform 提供
**Grafana**；**Sync**、**Uninstall** 與 record deletion 仍保留，但不把 Overview
做成 action wall。
## Lifecycle

- **Sync** refresh observed Platform membership／state。

- **Uninstall** 透過 Change Plan 從原始 target 移除 swallow-deployed runtime，確認對話框就核准它：
  uninstall 立即開始，Platform 頁面顯示它正在執行（安全開關打開時改在 **Change Plans** 等待，Platform
  頁面也會說明並附上連結）。uninstall 成功後 swallow 刪除 Platform record；uninstall 失敗時保留 record
  供診斷。若仍有 workflow 佔著 Platform 的 Server（停在等待處理的失敗部署，或仍在進行的部署），對話框會
  列出它，並請你確認在 uninstall 開始前由 swallow 取消它。部署進行中或失敗的 Platform 也會 uninstall，
  因為部署可能已經改過它的 Server；只有安裝從未開始的 Platform 會直接刪除。
- uninstall 的 Change Plan 被拒絕或過期，或 uninstall 失敗時，再按一次 **Uninstall**：會以這次選擇的選項
  重新提出 uninstall。uninstall 還在等核准時改選其他選項，會取代等待中的 plan。
- **Delete only** 只移除 swallow record／projection，不等於 host-side uninstall。
- Bulk action 仍受每個 Platform 的 lifecycle gate 限制。

每次核准的安裝或 uninstall 都會建立 Workflow。失敗時請檢視 Task，在支援的最小
層級 retry，不要直接重建 Platform。

精確 payload 與 lifecycle state 請見 active
[Platforms contract](../../../api-server/docs/development/api-contracts/api-server/platforms.md)
與
[Kubernetes explorer contract](../../../api-server/docs/development/api-contracts/api-server/platforms-kubernetes.md)。
