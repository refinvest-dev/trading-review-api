# 삭제 Tx·공통 잠금·조건부 저장

상태: [저장 설계](README.md)의 기술 우선안. [ADR-0001](../../adr/0001-transaction-bound-capabilities.md)·
[Analysis graph](../analysis-persistence/sql-locks-and-acceptance.md)를 유지하며 삭제 control row의 rank를 확장 검토한다.
이는 실행한 SQL/잠금 검증 결과가 아니다.

기존 Book 생성·Import 접수의 Account→Book 잠금과 삭제 표식 경합은
[Go 구현 및 PostgreSQL 검증](../../../engineering/BOOK_DELETION_SCOPE_VERIFICATION.md)을 따른다.

## Tx owner와 참여 능력

| 단계 | Tx owner·함께 저장할 것 | Tx 밖 |
|---|---|---|
| WUC-01 | Workflow: Record 차단/세대/request/count/closure/checklist/mapping·Analysis 영향 intent | 인증/authority·ID 발급·외부 cancel/delete |
| claim | 실행 소유 모듈의 짧은 queue Tx: nonce/epoch/finite lease·선점 receipt | 후속 parent 검증·외부 실행 |
| plan/late identity 보완 | Workflow의 짧은 Tx: 현재 control·원 plan·모듈별 항목/원 effect ref·예약 | Storage/Compute I/O |
| 모듈 purge batch | 해당 모듈 단독 또는 교차면 Workflow Tx: 자기 rows·남은 coverage·checkpoint | 외부 자원 삭제 |
| item finish/전체 완료·실패 | Workflow: exact proof·Analysis 참여 checkpoint·Record 진행/decision·due/lease | 외부 부재 확인·재전송 |
| remediation | Workflow: 원 FAILED/정당 control·새 요청·계획/검증 증거 연결·중복 방지 receipt | 운영 인증·원격 재검증 |

bootstrap bridge는 하나의 Runner callback 안에서 같은 Scope로 두 module.go를 bind한다.
업무 callback에는 작은 business capability만 전달하고 상대 모듈 내부 Aggregate/SQL·pgx.Tx·기술 Scope를 전달하지 않는다.

```go
// 설명용 workflow outbound port 단편. 식별자/참여 메서드 선언과 import는 생략했다.
// 실제 interface/package 생성·compile 증거가 아니다. 필요하면 함수 주입으로 충분하다.
type DeletionAdmissionTx func(
    context.Context,
    func(context.Context, RecordDeletionAdmission, AnalysisDeletionAdmission) error,
) error
```

callback의 receipt는 commit 전 provisional이다. 모듈 참가자가 자체 Begin/Commit하지 않는다.
Tx 누락·종료/foreign pool capability·중첩은 오류이며 pool fallback/자동 savepoint가 없다.
DB callback 내 goroutine 병렬 작업·외부 I/O·원격 권위 조회를 하지 않는다. Context는 취소/deadline/trace용이며 Tx service lookup이 아니다.

## 삭제 control을 포함한 상대 순서 후보

```text
신규 public command만 request namespace fence
 -> 필요한 Account control carrier 집합(안정 순서)
 -> Account -> Book -> 필요한 Session/Artifact -> 필요한 NormalizationRun
 -> 현재 Guard/semantic 비교 -> 필요한 logical claim fence
 -> 필요한 AnalysisRun -> 해당 execution Dispatch
 -> 필요한 DeletionRequest/control rows(안정 순서)
 -> closure/workset/item/checkpoint -> Stage/공유 resource guard 등 후속 row
```

모든 단계가 모든 row를 잠그라는 뜻은 아니다. admission의 부모 차단과 durable 영향 intent만으로 충분한 경로는 전체 child Root를 로드하지 않는다.
graph는 앞선 Record→Analysis 상대 순서를 보존하고 DeletionRequest를 execution row 뒤/자기 workset 앞에 두는 **추가 후보**다.
실제 FK/unique/trigger·일괄 purge/cascade·ReprocessingRun/control rank와의 교차는 후속 전체 graph 검증 대상이다.
[재처리 Tx 상세](../workflow-reprocessing-storage/transactions-and-publication.md)에 logical fence 뒤/AnalysisRun 앞의
ReprocessingRun rank 확장 후보를 연결했다. 이 상대 순서도 실제 전체 SQL/경합 검증은 미실행이다.
부족한 row를 뒤늦게 앞 rank에서 잠그지 않는다. 필요 집합을 미리 확정하고 불충분하면 현재 Tx를 끝낸 뒤 올바른 순서로 다시 계획한다.
published immutable Revision을 editable Aggregate로 잠그거나 stable lock 정렬을 원 hash/selection 순서로 재사용하지 않는다.

queue-only claim은 DeletionRequest/전용 queue 중 실제 실행 carrier만 선점하고 commit한다. 같은 Tx에서 parent를 추가로 기다리지 않는다.
현재 Core의 claim-time workset capture를 그대로 가져오면 이 조건이 성립하지 않을 수 있으므로 분리 검토한다.
renew/release가 parent 권위를 소비하면 위 graph를 사용하고, 자기 lease만 처리한다면 parent 역대기를 만들지 않는 별도 predicate를 검증한다.
root-independent carrier는 기존 T02의 Account 범위 우선안을 재사용 검토한다. request row 하나가 parent/child 공통 conflict fence를 대신하지 않는다.

## 반드시 참여해야 하는 writer

| 경로 | 차단/정합성 참여 |
|---|---|
| Account/Book/Session/Artifact 생성·상태/보존 변경 | count/membership에 영향을 주는 parent fence·현재 Guard |
| Normalization/Analysis/재처리 접수·입력 bind·grant·claim 후 실행 | 원 scope/phase·현재 data/control 권위·create send fence·adoption |
| 일반 Ledger/Analysis 및 R2/A2 공개 | 같은 parent/필요 logical fence·pointer/result/ACK 원자성 |
| DB purge·orphan sweeper·retention·resource adoption/cleanup | 보존 closure/control·같은 resource incarnation·삭제 예약 |
| child/remediation 진행·늦은 effect identity 반영 | 원 control 관계·요청별 generation/lease·안정 request 순서 |
| Member cascade·운영 인계/restore | 다중 carrier 집합·권위/범위·quarantine. 서비스 간 원자성은 별도 gate |

한 writer라도 같은 membership fence에 참여하지 않으면 READ COMMITTED의 count/checklist 고정을 보장할 수 없다.
단일 DB/Tx만으로 Member authority의 외부 변경을 잠그지 않는다. 모든 child row를 한 번에 잠그는 방식의 비용/범위도 실측 대상이다.

## CAS·오류·시각

검증은 request owner/target/scope-generation·원 plan/effect ref·현재 claim epoch/nonce·현재 row version/lease·허용 state를 함께 사용한다.
renewal이 version을 올렸으면 finish Tx에서 current row를 reload하고 원 epoch/nonce·intent와 결속한다. 외부 시작 때 version을 무조건 재사용하지 않는다.
원 claim을 잃은 응답은 완료 저장 권한이 없다. absence 사실을 재사용하려면 새 claim 아래 같은 identity/proof를 다시 검증한다.
post-lock 시각으로 lease/deadline을 확인한다. 오래된 caller now·Tx 시작 시각을 lock 대기 뒤 실제 시각으로 간주하지 않는다.
lease renewal은 원 업무 SLA·expiry/예산을 연장하지 않는다. version/epoch/count 산술 overflow는 저장을 거절한다.

| 결과 | 처리 |
|---|---|
| due 작업 없음 | found=false/정상. 빈 workset이 전체 absent라는 뜻은 아님 |
| 조건부 저장 0건 | lease/version 상실·부재/차단·identity 불일치 등을 증거대로 분류. 무조건 conflict/성공 아님 |
| 일부 DML 뒤 실패 | callback error→전체 rollback. false/정상 receipt로 삼키지 않음 |
| Restore/coverage 손상 | 내부 integrity/복구 오류. 사용자 400·404·빈 계획으로 변경 금지 |
| 같은 기존 effect | full identity/내용 대조한 Existing만 반환. request/hash 하나만 같으면 부족 |

raw SQL/인자/SDK 원인을 public Wrap/Join/Unwrap chain에 붙이지 않는다. 기술 관측은 제한된 내부 진단으로 분리한다.
취소/panic에는 Runner rollback/cleanup 시도와 원 오류/panic을 보존한다.

## commit UNKNOWN

admission·item checkpoint·primary purge·최종 완료·remediation의 commit UNKNOWN은 각각 원 operation/request/plan/decision receipt로 복구한다.
권위 DB의 같은 fence/row로 조정하기 전 SELECT miss를 rollback 확정으로 보거나 새 요청/generation을 만들지 않는다.
모듈별 receipt가 한 Tx의 동일 decision에 속하는지 대조하고, 기존 commit이면 원 진행을 반환한다.
명시 replay-safe DB-only 단위의 opt-in retry와 transport/commit UNKNOWN을 구분한다. 외부 I/O를 포함한 Use Case 전체 자동 retry는 없다.
