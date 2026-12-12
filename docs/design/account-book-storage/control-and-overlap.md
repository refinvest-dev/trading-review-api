# T02/T03: Root 이후 control·중첩 삭제와 count

상태: [공유 Account 제어 행과 한정 PostgreSQL 검증](../../../engineering/ACCOUNT_DELETION_CONTROL_VERIFICATION.md)을 구현했다.
Account 삭제의 제품 의미는
[ADR-096 적용 설계](../workflow-deletion-storage/account-admission-and-coverage.md)를 우선한다.
[T01](transactions.md#t01-후속-source-대조와-writer-graph),
[제품 control 후보](https://github.com/refinvest-dev/context/blob/f16b48c4a0ff2521212465f1a382d464fad64d7c/docs/TRADING_REVIEW_DELETION_CONTROL_REVIEW_DRAFT.md), [기존 인계 계획](handover.md)을 연결한다.
Core source `6a4f11ca1228a803c9b1eccf334eaa2220ee3551`와 Go `00cc38ba5ce55f35a156858a59f03976a43db199` 기준이다.

## source가 보여 주는 범위

Core inventory는 접수 Tx에서 count 한 query를 실행한다. deletion worker는 별도 claim Tx에서 workset이 없으면
capture하며 plan/finish Tx와 원격 purge를 분리한다. claim에 capture도 들어 있다는 source 사실과, Go의
lease-only claim 권장안을 구분한다. lease guard는 request의 owner/target/scope/generation/version/state/token과
만료를 확인하지만 parent Root의 공통 fence/provenance까지 이 guard 하나가 증명하는 것은 아니다.
hasUnfinishedChildren은 Session task 경유이고 request record에는 독립 parent AccountID가 없다.
따라서 Session 0개·Root 소멸 후에도 필요한 공통 관계를 이 task가 항상 제공한다고 말할 수 없다.
이는 새 source 검토 결과이며 실제 데이터 손실·deadlock·조기 완료를 재현했다는 주장이 아니다.

## T02: 공통 control anchor 우선안

provenance는 원 owner/target/parent·scope/generation·원본/remediation/계획 연결이다. **공유 잠금 기준과는 다르다.**
서로 다른 parent/child request row를 각각 잠그는 것만으로 두 요청의 purge가 직렬화되지는 않는다.
Root를 PRIMARY purge한 뒤에도 object 정리·lease 완료·remediation 등 mutation이 남을 수 있으므로
Account/Book row만을 영구 fence로 가정하지 않는다.

우선안은 Record 소유의 **Account 범위 공유 control anchor**를 Root와 독립된 수명으로 사용한다.
기존 control carrier가 그 공유 identity·수명을 만족하면 재사용하고, 그렇지 않으면 최소 carrier를 별도 설계한다.
새 업무 Aggregate/engine이나 복제된 전체 Account 모델이 아니라 공통 잠금 identity/관계용 기술 저장이다.
업무 차단/세대·tombstone의 권위는 Record에 남고, anchor row가 새로 모든 업무 상태의 정본을 복제하지 않는다.
Go의 현재 테이블 적용 범위와 검증은 위 구현 기록을 따른다. Account 삭제와 나머지 writer·운영 비용은 후속 범위다.

| 대안 | 장점 | 아직 필요한 조건/비용 |
|---|---|---|
| 살아 있는 Root row만 잠금 | 기존 표본/소유 모델 이용 | Root 뒤 mutation·Session 0개 관계를 해결하지 못하면 단독 사용 불가 |
| 공유 control carrier row: 우선안 | Root 이후에도 같은 identity를 잠그고 관계/존재를 검증하기 쉬움 | 모든 writer 진입·신규 Account와 원자적 초기화·legacy 준비·retirement/조회 비용 |
| transaction advisory lock | Root row 없이 같은 논리 identity를 잠글 수 있음 | 정확한 key namespace/충돌 정책·모든 경로 참여·같은 실제 Tx·lock 관측/부하 검증. provenance/영속 Guard는 별도로 필요 |

row 우선안은 Go 활성화 전에 기존 Account/control의 검증된 carrier가 준비돼야 한다. 새 Account에는 자신의
Insert·멱등 mapping과 함께 carrier 초기화가 원자적이어야 한다. client parent나 임의 ID로 runtime lazy upsert하지
않으며 carrier 부재를 pool/다른 request lock으로 대체하지 않는다. legacy 초기화·FK/Member 탈퇴·보관 정책은 E01/E02 gate다.
공유 Account fence는 같은 Account의 다른 Book도 직렬화하므로 비용을 측정한다. shared/exclusive 최적화는 보류한다.

advisory 대안을 쓰더라도 transaction 범위로 한정하고 session lock을 pooled connection에 남기지 않는다.
advisory lock은 불참 writer를 DB가 자동으로 참여시키는 장치가 아니다. namespace/identity를 임의 hash로 축약하거나
서로 다른 scope의 키 충돌을 모른 채 적용하지 않는다. PostgreSQL 공식 [advisory 설명](https://www.postgresql.org/docs/17/explicit-locking.html#ADVISORY-LOCKS)을
대조했으며 성능 우위·최종 선택을 검증하지 않았다.

## 읽기 replay·정상 접근·mutation의 분리

| 경로 | 필요한 판정 | 필요 없는/금지한 것 |
|---|---|---|
| committed DELETE replay/status | 현재 인증/operation 권한 + owner-filtered key/fingerprint/request control snapshot | Root ACTIVE/존재·새 claim/세대·Worker 실행 없음. DELETE에는 delete scope 유지 |
| 정상 Get/List·새 admission/발행 | 현재 owner/parent·scope 차단/세대·허용 상태 | 삭제 request의 존재를 일반 접근 허용으로 사용하지 않음 |
| purge/checkpoint/remediation | 검증된 불변 관계→같은 anchor→정확한 request/계획·scope 세대·현재 lease/state/version | Root ACTIVE 요구로 cleanup을 막지 않음. 불명 관계/만료 lease를 성공/부재로 처리하지 않음 |

read-only replay는 새 claim이 가능한 기존 Claim API와 구분한 작은 조회 능력 후보로 둔다. 동일 mapping/current
request·payload 충돌·committed mapping 없음·불완전 mapping을 구분한다. miss 뒤 신규 command는 T01 fence/uniqueness를
최종 확인한다. raw SQL/pgx nullable/Domain Aggregate를 모듈 contract로 노출하지 않는다. 필요한 consumer가 확정되기
전 interface/package를 생성하지 않으며 함수를 주입해도 같은 의미/Tx 경계를 유지한다.

정리 mutation의 parent ACTIVE를 요구하지 않는 것은 권한 없는 범위 삭제 허용이 아니다. lease CAS의 권위는
그 request에만 있고 parent lease로 child를 완료하지 않는다. provenance 누락은 진단/인계 복구 대상으로 남기며
client/ID 추론으로 채우지 않는다. control carrier retirement는 진행/재개 가능한 모든 승인 mutation·lease/remediation
수명과 기존 audit/삭제 보관 한도를 함께 만족해야 한다. COMPLETED 즉시 공통 anchor를 제거하거나 무기한 보존하지 않는다.

## T03: count와 coverage를 고정하는 짧은 Tx

권장 흐름은 public request fence 확보(신규 public command만)→anchor/필요 scope 확보·재검증→semantic claim 판정→요청 시점 membership/count와 복구 가능한 cleanup 범위
확정→차단/generation/tombstone/request·Analysis 취소/계획·mapping 저장→commit이다. 신규/완료 요청의 replay는
별도이며 같은 실제 Runner Scope의 Record/Analysis capability를 bridge가 연결한다. callback 전후에 pgx.Tx를 넘기거나
외부 Compute/Storage/authority를 호출하지 않는다. 실패하면 count·계획·차단까지 모두 rollback돼야 한다.

같은 Tx 안에서도 상태를 먼저 DELETION_PENDING으로 바꾼 뒤 ACTIVE-only로 count하면 자기 대상이 빠질 수 있다.
정의한 t0 membership은 자기 상태 전이의 SQL 배치 순서와 무관해야 한다. 현재 Core는 상태에 제한 없는 scoped row를
센다는 사실을 구분한다. 일반 목록의 ACTIVE/ARCHIVED 필터를 deletion inventory에 복사하지 않는다.

처음 count와 필요한 논리 closure/locators를 보존하거나, 상세 capture를 늦출 수 있는 보존/참조 증거를 남긴다.
다른 purge가 locator를 먼저 없애도 단순 fresh query로 원 계획이 복구된다고 하지 않는다. DB 집계/INSERT SELECT·
bounded manifest를 검토하되 모든 canonical row를 []Aggregate로 적재하지 않고 Tx 크기/잠금 비용을 실제 측정한다.
checkpoint는 Count가 아니며 실제 부재 증거를 검증한다. Analysis/Reprocessing 미구현의 기본 0·LEGACY_PARTIAL을
검증된 부재로 바꾸지 않는다. 처음 snapshot의 의미를 [제품 후보](https://github.com/refinvest-dev/context/blob/f16b48c4a0ff2521212465f1a382d464fad64d7c/docs/TRADING_REVIEW_DELETION_CONTROL_REVIEW_DRAFT.md#count논리-대상실행-대상의-세-경계)와 일치시킨다.

### overlap 예시

```text
child C: Book B 삭제 요청, 당시 books=1 (이 값은 이후에도 고정)
parent P 시점 1: B row가 아직 pending -> P의 books에 B를 한 번 포함 (C의 1을 더하지 않음)
parent P 시점 2: B row는 purge, C의 object 정리는 미완료 -> P의 live books=0일 수 있음
                 그래도 C의 남은 정리 범위·부모 관계를 보존하고 완료 증거 확인
```

P는 C/검증된 remediation의 cleanup coverage를 의존하며, C가 P의 정상 ACTIVE/완료를 기다리게 만들지 않는다.
원 C가 FAILED면 그 audit/state/count를 유지하고 기존 remediation 규약으로 복구한다. parent deadline 연장·
child 자동 COMPLETED·generation 수치 덮어쓰기는 없다. 같은 physical object의 idempotent purge와 서로 다른
request의 checkpoint/lease authority를 구분한다. 완료 증거 인수/공유는 owner/scope/generation/locator·component
범위가 검증된 protocol이 필요하며 기본적으로 다른 request의 성공 표시만 복사하지 않는다.

### scope generation과 늦은 runtime identity

내부 Guard는 scope 종류/identity와 해당 generation으로 비교한다. Raw G가 바뀌어도 Book G가 그대로면
retained Revision/Analysis는 raw 삭제만으로 무효화하지 않는다. sourceDeletionGeneration pin도 다시 쓰지 않는다.
Core workset의 GREATEST로 만든 transport currentGeneration을 모든 scope에 통용되는 내부 세대로 복제하지 않는다.
기존 Compute/ACK scalar·hash의 wire 의미는 보존하고 필요한 projection/연결을 별도로 검증한다.

삭제 전 Run/attempt/dispatch가 늦게 job ID를 받으면 그 초기 identity에 결속한 reconciliation/task 보완을 검토한다.
unresolved는 absent가 아니다. 논리 count는 고정하고 late id/locator의 owner·attempt·세대/범위를 검증한다.
일반 admission/publication은 계속 차단되며 cancel 접수·TTL·ACK 성공만으로 purge를 완료하지 않는다.

## T02/T03 수용 계획

다음은 **미실행** 로컬 계획이다. 기존 표본 SQL/CI 성공을 아래 시나리오 완료로 표시하지 않는다.

| ID | 상황 | 검증할 결과 |
|---|---|---|
| T02-C01 | Session 0개 Book과 purge된 Root | 관계/provenance와 공통 anchor를 계속 식별, 불명 관계 fallback 없음 |
| T02-C02 | parent/child control이 서로 다른 request row 사용 | 두 mutation은 같은 Account carrier에서 충돌, 단독 request lock을 전체 fence로 오인하지 않음 |
| T02-C03 | parent 차단·Root 부재와 유효/만료 lease | 정상 접근 거절·정당한 cleanup 허용·stale lease CAS 0; parent lease로 child 완료 불가 |
| T02-C04 | control carrier 누락/legacy 관계 손상·retirement | 입력 유래 자동 생성/다른 pool fallback 없음. mutation 수명·기존 보관 한도 증명 |
| T02-C05 | read-only DELETE replay miss/불완전 mapping | 신규 claim/gen 없음·miss는 rollback 증거 아님, 신규 경로 최종 fence 재검증 |
| T03-O01 | 상태 변경과 count/plan 사이 publication/create/purge | 모두 fence 참여·t0 count/대상 일치, 실패 시 Analysis 포함 전체 rollback |
| T03-O02 | pending child / row 없는 child의 원격 잔여 | parent live count 중복 없음, 삭제된 row의 cleanup coverage는 보존 |
| T03-O03 | FAILED child·remediation과 parent 순서 | 원 audit/세대·checkpoint 유지·정방향 의존, 순환/자동 완료·SLA 연장 없음 |
| T03-O04 | 늦은 job ID/실제 locator와 같은 hash의 다른 owner | 초기 identity에만 계획 보완·count 고정·owner 격리, unresolved/ACK를 부재로 오인하지 않음 |
| T03-O05 | raw-only 변경·모듈 미구현 0·LEGACY_PARTIAL | Ledger/Analysis 보존·scope별 세대, 과거 count/provenance·실제 absence 증거 구분 |

다음은 T04/T05의 Snowflake 발급/seed·metadata 정밀도/Unicode/IANA와 E01/E02 실제 환경/인계 증거다.
정적 문서/기존 CI와 위 신규 수용 계획·실제 SQL·legacy/개인 데이터 DB 검증을 혼동하지 않는다.
