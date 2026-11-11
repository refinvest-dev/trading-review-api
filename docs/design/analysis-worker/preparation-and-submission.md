# AW01~03 — 준비·입력 binding·Compute 제출

상태: [Worker 명세](README.md)의 후보. 저장 원자성은 [접수/준비](../analysis-storage/admission-and-preparation.md)와
[공통 Tx/잠금](../analysis-storage/transactions-and-locks.md)을 따르며 새 production Port/SQL을 만들지 않는다.

## AW01 claim과 현재 실행 권위

| 구간 | 동작 | 조건/결과 |
|---|---|---|
| claim Tx | due queue 항목을 finite lease로 선점 | owner/token/version·원 intent·dispatch identity 저장 후 commit |
| parent-first Tx | 검증 carrier/parent·Run/source·claim·현재 data Guard 확인 | stale/차단이면 외부 실행하지 않고 정당한 control 경로로 분기 |
| commit 뒤 | 이번 단계의 작은 work receipt 사용 | Tx capability/Root/취소된 HTTP ctx를 밖으로 보관하지 않음 |

queue row를 잡은 채 parent를 역으로 기다리지 않는다. claim 성공이 Compute 호출 허가나 불변 input proof는 아니다.
동일 process 이름으로 재기동해도 이전 lease를 소유하지 않는다. 시간 경과·새 claim은 원 Compute token/key를 교체하는 근거가 아니다.
모듈 binding은 같은 실제 Tx에서 조립하고 parent/Run/Dispatch·필요 source/control 순서는 저장 설계의 graph를 유지한다.
stale Worker의 결과 저장은 원 claim epoch/nonce·intent와 현재 Run/Dispatch version/lease를 함께 검증해 거절해야 한다.
renewal로 row version이 진전할 수 있으므로 외부 작업 시작 때의 version을 완료 CAS에 그대로 재사용하지 않는다.
logical claim이 필요한 완료 경로는 그것을 대상 Run보다 먼저 획득한다. [P08 상세](../analysis-persistence/dispatch-and-recovery.md)의
current row reload·phase/operation 결속을 따르며 version 검사를 통째로 생략하지 않는다.

## AW02 입력 준비·채택

1. pending Run의 immutable source/config/version/policy와 original preparation intent를 복원한다. Restore가 오늘 default를 선택하지 않는다.
2. Record 공개 source capability로 V2 publication proof·Revision/manifest/supplement·current data lifecycle을 확인한다.
   admission 전에 거절할 입력을 Worker가 임의 보정하지 않는다. admission 뒤 proof 손상은 저장/운영 이상으로 구분한다.
3. bounded DB read/export→private spool→두 Artifact 생성/검증을 짧은 DB Tx 밖에서 수행한다. cursor를 연 채 Storage write하지 않는다.
4. 두 actual size/SHA·원 stable ref/media·source closure/count/order·전체 InputIdentity/hash를 확인한다. 원 fee/PnL/scale·zero/null을 보존한다.
5. 새 Tx에서 parent/Guard·claim·preparation incarnation·원 source/pin·expectedVersion을 재확인하고 두 descriptor+adoption을 BindOnce한다.

pair 전체 absent 또는 complete만 허용한다. 동일 complete pair의 Existing은 원 receipt이며 다른 bytes/reference로 재bind하지 않는다.
첫 파일만 만들고 종료·lease 교체·bind commit UNKNOWN은 원 intent/receipt로 조정한다. SELECT miss를 orphan proof로 사용하지 않는다.
파일 cleanup이 다른 Run의 shared adoption/active workspace를 지우지 않도록 원 resource scope·incarnation을 보존한다.
private R2는 일반 published Reader를 우회 허용하는 bool이 아니라 Workflow/attempt/stage-bound prepared source capability로 준비한다.

## AW03 create intent와 실제 응답

complete binding 이후 최초 attemptToken·deletionGeneration·retryPolicyVersion·result schema/hash pair·delivery cap을 고정한다.
Compute create key와 **stable fingerprint/root**, 실제 grant-bearing body·전송 의도/phase를 commit한 뒤 HTTP를 호출한다.
body/locator는 안전한 저장소에서 보호하고 trace/log에는 넣지 않는다. request를 재생성할 때 stable Artifact/config/version/hash를 바꾸지 않는다.
정본 create fingerprint에서 locator/expiry는 제외되지만 입력 ref/bytes·attempt·generation·delivery cap은 포함된다.

| 응답/장애 | 해석·후속 |
|---|---|
| 202 Accepted | 최초 job/Run/logical/token/generation/input hash·createdAt·attempt=1/grantRevision=0 검증. 작은 접수 receipt라 full status 필드를 기대하지 않음 |
| 200 replay | 기존 job의 **현재** status/attempt/grant revision·pins 검증. terminal도 가능하며 RUNNING/PENDING으로 초기화하지 않음 |
| capacity 503/TRADING_REVIEW_CAPACITY_EXCEEDED | 정본의 no-job/no-idempotency-record admission 거절. 원 key/fingerprint 유지·Retry-After와 Go 전송 예산 안에서 재시도 |
| 503/TEMPORARY_DEPENDENCY_FAILURE 등 사전 검증 거절 | 기존 UNKNOWN 접수의 부재 증거가 아님. 원 key/known job으로 복구하며 새 Run/key를 만들지 않음 |
| 409/422 등 | 정확한 envelope·key/Artifact/version/요청 의미로 분류. 이전 외부 효과가 불명확하면 이번 거절만으로 과거 UNKNOWN을 지우지 않음 |
| timeout·응답 단절·잘못된/부분 응답 | 원 create intent UNKNOWN. 알려진 job 조회 또는 동일 key/stable fingerprint replay로 조정 |

202/200은 같은 DTO가 아니다. Accepted의 createdAt과 이후 exact status의 retryCutoffAt을 결속하고 검증한다.
원 create attemptToken과 현재 Compute attemptToken도 다를 수 있다. replay body의 최초 token을 현재 token으로 고쳐 fingerprint를 바꾸지 않는다.
create replay는 기존 grant/attempt를 바꾸지 않는다. 새 locator를 보내도 이미 접수된 job의 grant refresh가 되지 않는다.
확실한 미접수 뒤 fresh grant-bearing create intent가 필요하면 원 stable identity/key를 유지하는 허용 전환과 이전 intent 이력을 명시한다.
unresolved UNKNOWN 상태에서 기존 전송 자료를 덮거나 새 key로 접수해 중복 job을 만들지 않는다.

현재 Compute submit의 size/implementation/version 사전 검사가 repository key 조회 전에 실행될 수 있다.
따라서 모든 503/검증 실패를 capacity 거절과 동일하게 취급하지 않는다. 알려진 job의 status/retained result 확인도 현재 registry 재선택과 다르다.
key 기반 효과를 권위 있게 해소할 수 없으면 unresolved/운영 복구 gate로 남긴다.

Compute key/최소 receipt는 영구 보관이 아니다. terminal/삭제 뒤 원 기록이 사라질 수 있는 창을 지나면 같은 key의 create가
새 job을 만들 수 있으므로 자동 replay 안전성을 주장하지 않는다. 검증한 retention/fence 아래 기존 effect를 해소할 수 있을 때만 재전송한다.
known job의 404를 create 재호출로 바꾸지 않고, 원격 보관 창/삭제 여부가 불명확한 UNKNOWN은 원 intent와 차단을 유지해 별도 복구한다.
job 생성 후의 cutoff를 새로 시작하는 재접수로 이 문제를 숨기지 않는다. Analytics Run 단위 create fence/실제 부재 공백은 AW10 gate다.

## 응답 저장·재시작

외부 응답 뒤 새 Tx에서 현재 parent/Guard·Run·claim·원 create identity를 비교해 job binding/accepted receipt·nextDue를 저장한다.
처음 valid Compute acceptance를 확인한 Go Run은 정본대로 RUNNING으로 전이하되, 이미 terminal인 Run을 지연 응답으로 되돌리지 않는다.
binding commit UNKNOWN은 원 Go fence/receipt와 원 Compute key/job을 따로 복구한다. 둘을 같은 DB rollback으로 해석하지 않는다.
old Worker의 응답은 현재 claim CAS 없이는 저장할 수 없으며 새 Worker는 원 intent를 복원한다.
이미 commit된 Go 접수를 Compute 503/응답 유실 때문에 미접수로 돌리거나 브라우저 요청을 계속 대기시키지 않는다.
job 생성 전 Go 준비/503 전송 예산은 미확정이다. Compute 생성+24h cutoff를 아직 없는 job의 준비 deadline으로 사용하지 않는다.
