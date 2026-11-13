# 재처리 Tx·공통 잠금·최종 원자 공개

상태: [저장 설계](README.md)의 WUC-11 기술 우선안. [ADR-0001](../../adr/0001-transaction-bound-capabilities.md)·
[삭제 control graph](../workflow-deletion-storage/transactions-and-locks.md)·[Analysis graph](../analysis-persistence/sql-locks-and-acceptance.md)를 확장 검토한다.
실제 SQL/전체 writer 경합과 제품의 latest 승자 정책을 검증한 결과는 아니다.

## Tx owner와 receipt

| 단계 | owner·같은 Tx의 원자 범위 |
|---|---|
| parent 접수/retry | Workflow: 현재 Guard/identity·logical 관계·Run/원 Dispatch/mapping, 또는 채택 시 WP02 failure decision |
| Record child intent/준비 | Record 단독의 짧은 Tx. parent/attempt·source/child binding·stage/준비 receipt. 교차 intent가 필요하면 Workflow Tx |
| private Analysis 접수 | Workflow: Record prepared-source 권위·Analysis child Run/Dispatch·원 parent 역할/binding |
| child input/stage checkpoint | 각 모듈의 짧은 Tx·같은 source/policy/현재 control·자기 CAS/receipt |
| 최종 공개 | Workflow: requested children·lineage/difference·허용 pair·parent 완료/logical success·각 disposition/ACK |
| 취소/실패 | Workflow: 원 terminal decision·child 차단·logical active 처리·cleanup/effect 보존 |

bootstrap bridge/module.go가 같은 pool의 동일 실제 Scope로 참여자를 bind한다. 각 모듈은 자기 rows만 처리하며 독립 commit하지 않는다.
업무 callback에는 작은 business capability만 전달한다. Domain/SQL row·pgx.Tx·기술 Scope·모듈 root handle을 C/Q/Result로 넘기지 않는다.
Tx 없음/종료/foreign pool/중첩은 오류이고 Context Tx lookup·pool fallback·자동 savepoint가 없다. callback DB 작업은 같은 goroutine에서 순서대로 수행한다.
인증/원격 registry·Compute/Storage I/O·hash/대량 bytes 수신은 Tx 밖이다. receipt는 commit 전 provisional이며 성공 응답/ACK를 먼저 발행하지 않는다.

## ReprocessingRun rank 추가 후보

```text
새 public command만 request namespace fence
 -> 공통 carrier 집합 -> Account -> Book -> 필요한 Session/Artifact
 -> 필요한 기존 NormalizationRun
 -> 현재 Guard/semantic 비교 -> 필요한 typed logical fences 전체(안정 순서)
 -> ReprocessingRun 집합(실패 retry parent/현재 Run 등 안정 순서)
 -> 필요한 AnalysisRun -> 해당 execution Dispatch
 -> 필요한 DeletionRequest/control rows -> closure/workset/item
 -> sealed Stage/ACK/공유 resource guard 등 후속 row
```

기존 Record child NormalizationRun→logical fence→AnalysisRun·삭제 control의 상대 순서를 보존하고 ReprocessingRun을
logical fence 뒤/AnalysisRun 앞에 두는 **검토 후보**다. Domain의 parent/child 이름이 물리 row rank를 정하는 것은 아니다.
모든 단계가 모든 row를 잠그지는 않는다. 참조의 preflight 조회는 최종 권위가 아니며 필요한 lock 집합을 확정한 뒤 현재 binding을 다시 확인한다.
ReprocessingRun을 먼저 잡은 채 나중에 앞 rank의 logical/Record child row를 추가로 기다리지 않는다. 집합이 달라졌으면 현재 Tx를 끝내고 새 계획으로 진입한다.
typed fence의 namespace/정렬은 잠금 구현 후보일 뿐 canonical hash root 변경이 아니다. 새 child 생성의 FK key-share·unique·trigger·cascade도 검증한다.
claim Tx는 execution carrier만 선점하고 commit한다. queue lock을 쥔 채 parent를 기다리지 않으며 cancel/failure/publish/cleanup도 같은 상대 순서를 따른다.

ordinary Import·Analysis admission/publication·retention/삭제·parent/child 실행·remediation·resource adoption/cleanup의
모든 writer가 같은 parent/필요 fence에 참여해야 한다. 표본 실험·모듈 함수 호출 순서만으로 전체 graph를 입증하지 않는다.
다중 Book/source 집합과 Member cascade·root-independent carrier의 관계도 기존 삭제/control gate에 연결한다.

## 최종 공개 전 확인할 사실

- parent의 현재 업무 attempt/phase·claim epoch/nonce/lease·current row version과 원 source/target/outputs/publish binding.
- Record의 현재 owner/Book·필요 source lifecycle/Guard·정확 scope-generation. raw-dependent 입력과 retained source 분석을 구분.
- requested child의 parent/역할/ID·Compute effect/attempt·input/version/config/result pair·불변 prepared receipt와 sealed/verified stage incarnation.
- 자기 모듈 저장에 남은 receipt가 취소/새 incarnation으로 무효화되지 않았음. 완료 child의 live lease가 계속 존재할 필요는 없음.
- source/target lineage의 owner/Book·중복/self/cycle·unknown legacy와 필요한 proof. 단순 DAG edge 존재만으로 payload/source identity가 일치하지는 않음.
- 채택된 공개/수명 정책의 현재 판단 조건. reserve/cutoff·새 failure code는 ADR-073 미채택 상태에서 임의 활성화하지 않음.

renewal로 row version이 바뀌면 현재 row를 reload하고 원 epoch/nonce·intent를 검증한다. 모든 version을 무시하거나 시작 때 version을 무조건 고집하지 않는다.
post-lock 시각을 사용하고 오래된 caller/Tx 시작 시각을 실제 현재 시각으로 간주하지 않는다. lease/예산/시각 산술 overflow는 거절한다.

## WUC-11의 원자 변경

```text
full binding·현재 권위·prepared receipts 검증
 -> 요청한 R2/Record immutable namespace 공개
 -> 요청한 A2/result·Run/Dispatch 공개 완료
 -> source→target lineage·승인한 difference summary
 -> Record 소유의 허용된 Book latest pair
 -> ReprocessingRun COMPLETED·logical active 종료/success receipt
 -> 각 child의 disposition·고정 ACK Outbox·원 decision receipt
 -> 단일 COMMIT
```

R2+A2는 둘 다 준비한 뒤 한 Tx에서 공개한다. R2만 ordinary publication으로 공개하고 A2를 붙이지 않는다.
Record prepared publication은 원 Session ACCEPTED/createdRevision을 바꾸지 않는 별도 참여 능력이다. Analysis는 AUC-10/APC-P13의 private 참여 경계다.
모듈이 내부를 자체 조립하고 Record는 Analysis를 import하지 않는다. Workflow가 공개 참여자들을 같은 callback에서 조율한다.
부분 DML·pointer/logical success·ACK 저장/CAS 실패는 callback error로 전체 rollback한다. false/정상 receipt로 실패를 삼키지 않는다.

| 요청 outputs | 새 공개 대상 | latest/pair 조건 |
|---|---|---|
| R2+A2 | exact R2와 그 R2를 참조한 A2 | 허용된 정책 아래 pair를 함께 전환 |
| R2만 | exact R2, A2를 가짜 생성하지 않음 | publishAsLatest=true의 기존 A1 유지/해제 정책은 WF-G04 미확정 |
| A2만 | 원 retained Revision의 exact A2, R2 생성 없음 | 현재 latest Revision과 source가 다른 경우 임의 pointer rewind/불일치 pair 금지 |

publishAsLatest=false는 historical outputs 공개와 parent 완료만 반영하고 현재 pair를 유지한다.
true의 동시 Import/다른 재처리 승자·source base·pointer CAS 의미는 별도 정책이다. 내부 version CAS는 승자 정책 채택을 대신하지 않는다.
last commit wins/startedAt 순서·implicit rewind를 편의로 선택하지 않는다. 허용 의미가 없는 경로는 gate를 닫기 전 활성화하지 않는다.

difference는 pinned source/target 불변 결과·count/status/version의 비교 설명과 참조다. Metric 정의가 다른 값은 old/new를 병렬로 설명하고
그것을 comparable trend로 연결하지 않는다. Go가 Python 계산/인과 추론을 재실행하거나 generic 전체 payload diff를 필수 저장하지 않는다.
summary의 정확 projection/consumer·큰 fan-out 비용은 기존 WF-G07/수용 gate다.

## 물리 공개와 Existing/UNKNOWN

final Tx에서 큰 stage를 다시 읽어 검증/재parse/복사하지 않는 immutable namespace metadata 승격을 우선 검토한다.
그러나 private/public FK·stable ID/ordinal·참조/unique·최종 constraint 확인 때문에 대량 이동이 필요하면 그 비용을 측정해야 한다.
short Tx라고 선언하는 것으로 해결되지 않는다. 기존 공개 query가 private rows를 필터 없이 볼 수 있는 모델도 허용하지 않는다.

Existing은 원 parent/업무 attempt/child IDs·source/target/policy·stage/result binding·lineage·publication decision/ACK binding이 정확히 일치할 때만 원 receipt를 반환한다.
변하는 ACK delivery 상태/재시도·현재 queue row 존재 자체는 불변 publication 내용이 아니다.
[WFP-P17/19](../workflow-persistence/child-and-publication.md)의 원 decision proof 보존과 unresolved 복구 조건을 따른다.
같은 hash·child 하나의 public 상태만으로 전체 성공을 판정하지 않는다. 나중의 정상 latest 변경은 과거 publication receipt를 수정하지 않는다.
복구 시 현재 pointer가 과거 target과 다르다는 이유만으로 과거 commit을 실패로 보거나 pointer를 되감지 않는다.
commit UNKNOWN은 원 logical/fence/decision receipt·두 모듈의 영속 결과/Run/outbox로 조정하고, 해소 전에 실패/새 retry·orphan purge를 확정하지 않는다.
명시 replay-safe DB-only opt-in retry와 external effect/commit UNKNOWN은 다르다. 외부 I/O를 포함한 Use Case 전체 자동 재실행은 없다.
