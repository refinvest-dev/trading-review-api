# Analysis Tx·잠금·CAS·UNKNOWN

상태: [저장 설계](README.md)의 기술 우선안. 실제 전체 SQL/FK/unique lock graph·경합 검증은 남아 있다.
Tx 수명은 [ADR-0001](../../adr/0001-transaction-bound-capabilities.md), 공통 순서는
[IT-T01](../importing-decisions.md#it-t01--공통-잠금-우선안-정합화)을 따른다.

## Tx 소유자와 callback 능력

| 작업 | Tx owner·동일 Tx 안의 변경 | Tx 밖 |
|---|---|---|
| 접수 | Analysis: current Guard/claim·Run/Dispatch·pin/receipt | authority/registry·신규 Snowflake 발급 |
| 입력 binding/실행 CAS | Analysis: 현재 claim/Run·두 descriptor/adoption 또는 원 create/grant intent | source export·Storage/Compute |
| 일반 publication | Analysis: 결과/Run·Record Book pointer·disposition/ACK | bounded 수신/검증·ACK HTTP |
| R2/A2 최종 publication | Workflow: Record+Analysis·lineage/latest pair·재처리 완료·각 outbox | 두 모듈 계산·Storage·검증 |
| 삭제 요청 | Workflow: Record Guard/generation/request/checklist·Analysis 차단 | Compute cancel·실제 purge |
| queue/ACK claim | 해당 Worker의 자기 짧은 Tx, parent scope 획득 없이 종료 | 원격 전송·후속 current 검증 Tx |

bootstrap bridge가 Runner callback 안에서 같은 Scope로 Record와 Analysis를 bind한다. 각 module.go는 자기 내부를 조립하고
consumer가 필요한 business capability만 callback에 제공한다. 기술 Scope/pgx.Tx·module root/거대 UoW를 Application 인자로 넘기지 않는다.

```go
// 작업별 outbound port의 설명용 단편. rc는 Record 공개 contract alias다.
// Production type/선언이 아니며 별도 interface가 불필요하면 함수 주입으로 충분하다.
type PublicationTx func(
    context.Context,
    func(context.Context, rc.Publication, PublicationWriter) error,
) error
```

일반 Analysis Publication도 상대 pointer 변경에 같은 Tx 참여가 필요하지만 workflow engine이 필요한 것은 아니다.
Workflow 최종 Tx에서는 두 참여자가 자체 Begin/Commit하지 않는다. capability는 callback 종료 시 만료한다.
Ctx는 취소/deadline/trace 전파와 Runner의 private 중첩 marker 용도다. business Tx lookup/service locator가 아니다.
Tx 없음·종료 capability·foreign pool·중첩은 오류이고 pool fallback/자동 savepoint는 없다. DB callback에서 goroutine을 분리하지 않는다.
Go type system이 보관/복사/병렬 사용을 모두 막지는 못하므로 runtime·architecture 검사가 필요하다.

## parent-first 공통 graph

```text
public request namespace fence (해당 command만)
 -> 검증한 Account control carrier -> Account -> Book
 -> 필요한 source Session/Artifact (각 안정 ID 순서)
 -> 필요한 source NormalizationRun
 -> 현재 Guard 뒤 논리 claim/기존 성공 receipt fence (해당 경로만)
 -> 대상 AnalysisRun (안정 ID 순서) -> 해당 Dispatch -> sealed Stage/ACK·cleanup 등 후속 row
```

이는 공통 상대 순서의 확장 후보이며 모든 경로가 모든 row를 잠그라는 뜻이 아니다. published immutable Revision 자체는
편집 Aggregate로 잠그지 않는다. 논리 claim fence가 필요한 경로는 대상 AnalysisRun을 잡기 전에 획득하고 역순으로 추가하지 않는다.
request receipt는 앞서 획득한 namespace fence 아래 의미를 판정하며, source lifecycle/물리 purge 보호 row·암묵 FK/unique 잠금은 SQL 상세에서 확정한다.
Book/Account fence가 먼저 직렬화하는 보수적 baseline을 유지한다. stable ID lock 정렬과 원 hash/selection 순서는 별개다.
Analysis-only 최적화가 Record lifecycle/pointer와 다른 parent 순서로 진입하지 않도록 전체 writer 목록을 대조한다.

| 경로 | 참여/금지 조건 |
|---|---|
| public 접수/replay | fence 선점 후 current Guard, 그 뒤 CompareClaim/논리 동등성. key 선점만으로 Replay 응답 금지 |
| input bind/실행/일반 발행 | carrier/parent→현재 Guard·source/pin→필요 logical claim fence→AnalysisRun→Dispatch/Stage. logical fence를 Run 뒤 추가하지 않으며 public key 없는 Worker는 나중에 namespace fence를 잡지 않음 |
| composite R2/A2 | Workflow가 필요한 source/target 집합을 먼저 정렬·같은 parent 선점. private source 권위와 두 stage/current pair 확인 |
| 삭제 요청/count 고정 | 같은 parent를 모든 child 생성/발행 writer가 배타 선점한 뒤 scope closure/count/checklist를 정확히 저장 |
| queue/ACK/cleanup | queue-only claim commit 후 parent-first 별도 Tx. queue lock을 가진 채 parent를 역으로 기다리지 않음 |
| purge/status/replay | Root-independent control carrier·정확 삭제 request/scope/generation. 정상 ACTIVE read로 대체하지 않음 |

fence 확보는 직렬화이고 semantic claim 판정과 다르다. 같은 owner+operation+key/다른 Book 요청도 같은 namespace에서 경쟁한 뒤
각 current 권한과 원 payload로 판정한다. 먼저 별도 Tx에 public 예약을 commit하는 방식은 선택하지 않는다.
새 Account가 아닌 Analysis는 기존 carrier를 검증하며 purge 뒤 임의 lazy upsert로 재생성하지 않는다.
Book guard 미참여 writer가 하나라도 있으면 READ COMMITTED count/checklist 안정성을 보장할 수 없다.

## CAS·시각·오류

변경은 expected Run version·현재 claim owner/token/lease·attempt/preparation incarnation·원 source/input/config/version pair·
operation별 현재 data/control Guard를 함께 확인한다. scopeGeneration scalar 하나로 모든 Raw/Book/control 의미를 대체하지 않는다.
lease 만료 판단은 lock 대기 뒤 관측한 승인 DB 시각과 정본 equality를 사용한다. callback 진입 시각·오래된 caller now나
transaction 시작 CURRENT_TIMESTAMP를 post-lock 실제 시각으로 간주하지 않는다. metadata와 hash 원본 시각은 별도로 보존한다.

| 결과 | 분류 |
|---|---|
| Update 0건 | 부재/삭제·expectedVersion·claim/lease 상실·source/pin 불일치를 현재 문맥으로 구분. 정상 성공/무조건 conflict 아님 |
| Restore/불변식·hash 손상 | 내부 integrity/storage 이상. 빈 View·404/사용자 400으로 바꾸지 않음 |
| unique 충돌 | 동일 source/full binding의 Existing 또는 실제 conflict를 권위 상태로 판정. 범용 성공/upsert 금지 |
| 부분 DML 뒤 실패 | callback까지 전파해 전체 rollback. false/정상 receipt로 삼키지 않음 |
| callback 취소/panic | Runner cleanup/rollback 시도·원 오류/panic 보존. cleanup 원인은 안전한 내부 관측으로 구분 |

## commit 결과 불명확과 재시도

DB admission·input bind·publication UNKNOWN은 원 operation key/Run/intent/receipt 및 권위 DB의 같은 unique/row fence로 조정한다.
취소된 요청 ctx/읽기 replica를 쓰지 않으며 새 connection SELECT 0건만으로 이전 Tx abort를 확정하지 않는다.
원 publication이 존재하면 같은 binding/result/pointer/outbox만 복구하고 재발행·새 ID·orphan purge를 시작하지 않는다.
입력 adoption UNKNOWN도 같은 원칙이다. state 확인이 불충분하면 unresolved로 유지한다.

40001/40P01의 명시 replay-safe DB 단위만 opt-in retry한다. 매 시도 새 Tx/binding/Restore·현재 Guard 판정을 수행한다.
40003/transport UNKNOWN·cleanup 실패·취소/deadline·budget 소진을 같은 class 40 또는 retryable=true만으로 반복하지 않는다.
외부 Artifact/Compute/ACK 작업을 포함한 전체 Use Case는 자동 반복하지 않는다. retry 수·backoff/jitter는 Worker/운영 gate다.
Member authority 확인과 Go commit 사이의 선형화는 여전히 미해결이다. 공유 TR Tx·Book lock으로 Core Member 상태 변경까지 잠갔다고 주장하지 않는다.
