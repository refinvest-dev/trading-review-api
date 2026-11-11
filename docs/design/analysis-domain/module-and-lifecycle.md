# Analysis 공개 경계·저장·Lifecycle

상태: [Domain 설계 후보](README.md). 함수 서명/SQL은 후속 Use Case·저장 설계에서 실제 소비자 기준으로 확정한다.

## 모듈별 책임과 의존

| 소유자 | 제공/소비 능력 | 금지 |
|---|---|---|
| Analysis application | 접수/실행/검증/발행/조회·자기 취소/정리·ACK, Record 공개 Revision/Guard 소비 | Record Domain/Repository·DB row 직접 참조 |
| TradingRecord | published Revision·V2 proof·bounded exact unit/근거 조회, scope 권위·Book pointer | Analysis Metric·membership selection 해석·Analysis import |
| Workflow | 교차 삭제/복합 재처리 Use Case·같은 실제 Tx 조율 | 독립 Aggregate/Workflow Engine·상태 복제 |
| platform | 실제 Tx runner·HTTP transport·config/log·ID 알고리즘 | 삭제 권위·분석 status·version/hash business 규칙 |

Analysis port/outbound/records는 자기 소비 능력을 정의하고 Record의 contract와 같으면 직접 주입한다.
DTO/오류 의미 변환이 필요할 때만 adapter/outbound/tradingrecord를 둔다. 모든 Use Case에 interface를 강제하지 않는다.
inbound C/Q/Result와 public req/res를 분리하고 module.go가 내부 조립·Facade를 제공한다.
bootstrap은 Record→Analysis→Workflow 순서로 연결하며 모듈 중첩 internal에 접근하지 않는다.

## 저장 능력 후보

| 소비 능력 | 필요한 책임 | 모델/원자성 |
|---|---|---|
| RunStore | command의 scoped LoadByID·일반 mutable 상태의 expectedVersion/attempt 조건부 Update | Root만 bounded 로드. command용 로드도 Store 책임 |
| AnalysisReader | Run status/Review/Metric·selection page·complete immutable item read | 전용 read DTO. result/parent/Guard와 items/total의 일관된 snapshot |
| PublicationStore | verified stage→result/membership/index·Run 완료·모듈 ACK Outbox의 원자 변경 | Tx 필수·pool fallback/자체 commit 없음 |
| Dispatch/Artifact intent·ACK store | 원 create/update identity·claim checkpoint·adoption/cleanup·disposition 재전송 | 작은 소비자 Port. 하나의 BaseRepository/Save로 통합하지 않음 |
| Lifecycle capability | 현재 실행 차단/취소·result purge·실제 부재 checkpoint | Record Guard를 접근 최종 근거로 사용 |

신규 Insert는 AdmissionWriter의 Run+Dispatch+mapping 원자 단위에 포함하며 standalone 생성 능력으로 공개하지 않는다.
BindOnce·FinishFailure·Publication이 입력 채택·terminal FAILED/COMPLETED·관련 claim/후속 의도를 저장한다.
일반 RunStore.Update가 이 원자 경계를 우회하지 않는다. 상세는 [APC-P04~07](../analysis-persistence/queries-and-admission.md)·
[P11](../analysis-persistence/dispatch-and-recovery.md)·[P13](../analysis-persistence/stage-publication-and-lifecycle.md)을 따른다.
metric/status/명세 variant별 독립 SaveAll/CRUD를 미리 만들지 않는다. Run COMPLETED와 세 Metric/완전 evidence는 같은 publication 단위다.
변경 가능한 Root CAS와 append-only immutable rows를 구분한다. 저장 경계는 New/Restore 구조 검증과 관계 제약을 함께 적용한다.
거대한 result 전체를 Domain snapshot으로 만든 뒤 한 INSERT하는 방식보다 bounded stage/고정 checkpoint를 사용한다.

## 발행·UNKNOWN·ACK

일반 Analysis 발행은 Analysis Application이 짧은 실제 Tx를 소유한다. Record가 제공한 현재 scope/owner/Revision 권위와
동일 lock order/Tx participation 아래 Analysis result·Run·ACK Outbox를 반영하고, 필요한 Book latest Analysis pointer는
Record의 공개 참여 계약으로 갱신한다. Analysis adapter가 Record Book 테이블을 직접 수정하지 않는다.
Go의 [ADR-0001](../../adr/0001-transaction-bound-capabilities.md) Tx-bound capability를 따른다.

최종 CAS는 현재 Run/attempt·claim fence·exact input/config/version/result pair·sealed verified stage·현재 삭제 proof를 비교한다.
같은 publication의 full-binding Existing은 재발행하지 않는다. 다른 hash/attempt를 기존 성공에 덮지 않는다.
commit UNKNOWN은 원 key/fence/receipt를 권위 있게 재조회·조정한다. 조회 0건으로 실패를 확정하고 새 ID/새 key를 만들지 않는다.
remote create UNKNOWN과 grant update UNKNOWN은 각각 최초 exact request/key·expected revision/token을 유지한다.
public 요청 멱등 비교·Compute create/grant update 비교는 서로 다른 fingerprint다.

모듈 ACK Outbox는 결과 disposition과 같은 commit, 전송은 commit 뒤다. Analytics stale ACK는 과거 attempt 또는 증가한
삭제 generation 근거를 protocol대로 바인딩한다. Normalization stale 규칙을 그대로 복사하지 않는다.
ackId·Run/job/payload·transport SHA/result hash·attempt/generation·disposition과 stale 원인을 재전송 때 유지한다.
404/410은 무조건 성공이 아니다. pinned expiresAt 이후의 ACK_RESOURCE_EXPIRED 종료와 이전 404/409 incident를 구분한다.
ACK delivery 실패는 result 재발행이나 COMPLETED Run 재실행을 유발하지 않는다. failed/cancelled Compute에는 payload/ACK가 없다.
V1은 negotiated cap 아래 단일 bounded payload다. transport streaming은 새 chunk/range/pagination protocol과 다르다.

## 삭제·취소·purge

Record가 Guard/Generation/Tombstone·DeletionRequest/checklist를 소유하고 Workflow가 전체 진행을 조율한다.
Analysis는 자기 Run 실행 차단/Compute 취소·결과/Artifact/grant purge와 부재 확인 checkpoint를 소유한다.
Analysis 정리 상태가 아직 진행 중이어도 삭제 commit 이후 정상 조회/새 admission/발행을 허용하지 않는다.
전 모듈의 관련 write/발행 경로가 같은 scope/carrier/parent lock 규칙에 참여해야 한다.
request fence와 Guard 뒤 semantic claim의 구분은 [Import 통합 판정](../importing-decisions.md)을 바탕으로
Analysis 저장 소비자별 재검토한다. root purge 뒤에도 필요한 owner/control carrier를 임의 lazy upsert하지 않는다.

Raw-only는 기존 Ledger/Analysis를 보존한다. immutable sourceDeletionGeneration과 현재 Book/Raw proof를 혼용하지 않는다.
Book 전체 삭제는 결과/Artifact/key/grant·Compute 정리 대상과 shared source 의존 closure를 확인하고 실제 부재가 있어야 완료다.
TTL 도래·취소 요청 접수·404 한 번을 전체 삭제 완료로 취급하지 않는다. 이미 시작한 조회·Signed URL 철회는 별도 정책이다.
로그/trace·failure 원문에 locator·token·raw row·private evidence 전체 hash를 남기지 않는다.

## 복합 R2/A2

R2와 A2는 비공개로 준비하며 Analysis는 일반 published Revision read로 private R2를 요청하지 않는다.
Workflow에 묶인 source/target/attempt·scope·stage incarnation의 별도 prepared capability가 필요하다.
Run/결과의 준비 checkpoint와 일반 공개 status는 분리한다. A2 준비만으로 public COMPLETED/Book pointer를 노출하지 않는다.
VersionSet·lineage·hash·current generation을 검증한 최종 Workflow Tx에 Record와 Analysis가 참여한다.
Record 성공 뒤 Analysis 실패·commit 실패이면 R2/A2 모두 미공개·R1/A1 유지다. retry/UNKNOWN에서도 같은 원자 단위를 복구한다.
자기 모듈이 Begin/Commit하거나 R2를 일반 발행한 뒤 A2를 붙이지 않는다.

prepare/수신 custody는 PERSISTED가 아니다. 최종 공개 commit 후 각 모듈 ACK Outbox를 전송한다.
현재 terminal/ACK receipt TTL과 bounded orphan spool cleanup은 유지하며 [ADR-073](https://github.com/refinvest-dev/context/blob/f00d277681d18f03ce59e2013fc5bbe877ae3c30/docs/TRADING_REPROCESSING_RESULT_LIFECYCLE_DRAFT.md)
미채택 판단 창·새 custody ACK·무기한 staging을 구현하지 않는다. 임시 자원/미공개 결과는 채택/접근 차단을 확인한 복구 가능한 cleanup으로 정리한다.
