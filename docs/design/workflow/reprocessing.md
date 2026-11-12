# 재처리 source·private 준비·최종 공개

상태: [상세 설계 검토안](README.md). ADR-062/063/072의 immutable/원자 공개를 구체화한다.
[Ledger LUC-08](../ledger-usecases/publication.md)·[Analysis AUC-10](../analysis-usecases/publication.md)·
[APC-P12~14](../analysis-persistence/stage-publication-and-lifecycle.md)와 같은 경계다.

## 접수 identity와 입력 검증

source Revision/optional Analysis는 같은 owner/Book의 정확한 불변 source로 pin한다. target VersionSet은 exact compatibility/availability를
검증하며 nearest version fallback·source 수정·화면 조회 trigger·배포 시 자동 rerun을 하지 않는다. policy/actor/availability·
publish 의도와 requested outputs도 접수에 고정하되 **현재 wire가 출력 범위를 충분히 표현하는지는 WF-G01의 미해결 조건**이다.
public reasonCode로 SYSTEM_MIGRATION/SECURITY_FIX 운영 실행 권한을 얻지 않으며 운영 batch는 승인 plan을 별도로 요구한다.

| type | 필요한 source / 요청 산출물 | 실패/제약 |
|---|---|---|
| REPARSE_SOURCE | TTL/Guard가 유효한 raw·artifact metadata → 새 R2, 요청 시 A2 | snapshot은 raw 대체 불가. TTL 연장·backup 복구 금지 |
| REBUILD_LEDGER | canonical source set 또는 registered migration input → R2, 요청 시 A2 | 정확 schema/terms/migration 부재면 실패, 임의 migration 계산 금지 |
| RERUN_RECONSTRUCTION | canonical+terms → 새 manifest/ReviewUnit의 R2, 요청 시 A2 | Python 계산·정본 hash/보존식 적용 |
| RERUN_ANALYTICS | retained Revision → 그 Revision에 고정한 A2 | raw-only 삭제는 retained source 무효화 아님 |
| REEVALUATE_FINDINGS | exact compatible Metric/evidence/config 또는 해당 Revision → A2 | 불일치 시 실패, 자동 RERUN_ANALYTICS 승격 금지. 지원 Compute 실행 surface 별도 확인 |

입력 준비를 전부 admission Tx에 넣지 않는다. 짧은 접수 Tx에서 source/target·권위 proof·logical claim·
Record ReprocessingRun/Dispatch·public mapping을 고정하고 VALIDATING_INPUT/실행 checkpoint로 이어간다.
source unavailable/version unavailable의 durable failed Run과 즉시 HTTP 거절의 경계는 정본 Then과 오류 계약을 함께 대조해야 한다.
TR-ACC-DELETE-005/REPROCESS-002/008의 failed Run 요구를 편의상 preflight 422만으로 대체하지 않는다(WF-G01).

ADR-062 logical key는 owner/Book·sourceRevisionContentHash·optional sourceAnalysisResultHash·targetVersionSetHash·
optional analysisConfigHash·reprocessingType의 canonical JSON SHA-256이다. reason/trigger/시각/random ID/worker/attempt는 제외한다.
기존 public owner+operationId+key와 Compute create/grant key는 별도다. pin 복구 preflight는 최종 replay 승인이 아니다.
현재 Guard 뒤 원 full binding을 비교한다. 같은 내용의 다른 source pointer나 publish 의도 차이를 Go 임의 새 hash 필드로 해결하지 않는다.
진행/성공은 기존 Run/result, terminal 실패의 단순 replay는 원 실패, 명시 retry 가능 조건에서는 새 Run/attempt·retryOf로 연결한다.
source가 영구 삭제됐거나 target unavailable인 실패를 무조건 새 attempt로 생성하지 않는다.

## private R2 source와 A2 준비

1. Record가 원 reprocessing/attempt·source/target·scope proof에 결속한 child 실행 intent와 IDs를 보존한다.
   기존 ACCEPTED Session을 RECEIVED/VALIDATING으로 되돌리거나 일반 normalization active-session unique를 제거하지 않는다.
2. Python 출력은 Tx 밖 bounded 수신/transport·schema/section/count/reference·hash 검증을 거쳐 immutable stage를 seal한다.
   독립 검증 proof를 **같은 incarnation**에 결속한다. Record R2 준비는 Session ACCEPTED/createdRevision/latest 변경이 아니다.
3. Analysis는 별도 **prepared source capability**로 정확한 R2를 읽는다. 필요한 V2 supplement·manifest/units/근거 closure·
   input export/grant도 동일 private identity에 묶고 Tx 밖 생성 뒤 BindOnce한다. 일반 published Reader에 includeStaging bool을 추가하지 않는다.
4. A2의 Compute create/poll/검증/stage도 원 intent·claim/attempt·complete input/config/version binding을 따른다.
   Analysis의 공개 AUC-01로 private 작업을 우회 접수하거나 private A2를 public COMPLETED로 먼저 노출하지 않는다.

| prepared source 값 후보 | 확인할 보장 |
|---|---|
| reprocessing ID/attempt·owner/Book·source-target/pin·R2 identity | caller가 만든 struct만으로 권한이 되지 않음. Record 소유 intent/current Guard 대조 |
| immutable stage ref/incarnation·content/version/manifest hashes·검증 receipt | 동일 incarnation만 read/export. mutable stage 교체·hash-only 동일시 금지 |
| allowed purpose·bounded page/stream·validity/control 연결 | 해당 child Analysis 입력 준비에 한정. 정상 public Query로 비노출 |

small immutable DTO는 장기 접근권한이 아니다. 각 짧은 read/bind Tx에서 현재 권위를 검증하고 외부 Object I/O 뒤 재확인한다.
bounded reader/stream의 Close·취소·메모리 ownership은 소비자가 책임지며 무제한 result 배열을 capability에 넣지 않는다.

물리 모델은 미확정이다. private R2 public FK 부재를 해결하려고 먼저 published row로 만들지 않는다.
stable private/public identity·공유 immutable namespace·FK 적용 시점/constraint·stage 이동 비용은 Record/Analysis 저장 설계의 gate다.
metadata 전환만으로 짧은 Tx가 된다고 주장하지 않는다. 기존 Compute normalization의 Session/Run wire로 child를 안전하게
표현할 수 있는지도 별도다. Go 문서의 prepared ref가 새 Compute API/child 상태 계약을 만든 것은 아니다.

## 최종 단일 Tx의 참여자와 원자 묶음

final Tx owner는 Workflow Application의 작은 Tx 함수다. bridge가 [ADR-0001](../../adr/0001-transaction-bound-capabilities.md)에 따라
같은 실제 Scope로 Record→Analysis를 bind한다. 각 모듈은 자기 SQL만 수행하고 Begin/Commit 권한이 없다.

```text
공통 carrier/parent·현재 Guard → 필요한 logical fences → 원 Reprocessing/child Run
 → Dispatch·verified stages·참여 receipt 검증
 → Record R2 공개 + Analysis A2 공개/Run 완료 + lineage/difference
 → Record latest pair(요청한 경우) + Reprocessing COMPLETED/logical success
 → 각 child disposition/고정 ACK Outbox + COMMIT
```

이것은 원자 업무 묶음이다. 실제 SQL 잠금은 모든 writer가 공유하는 graph에 따라 **변경 전에 필요한 row/fence를 선점**한다.
모듈 함수를 호출한 순서만으로 global order를 증명하지 않는다. 여러 logical fence/Run·Record/Analysis 내부 resources의
결정적 순서·FK/unique/trigger 포함 graph는 후속 저장/Tx 수용 대상이다. queue claim Tx는 먼저 끝내고 parent-first Tx로 재진입한다.

발행 전에 exact source/target·requested outputs·same child/attempt·current claim epoch/nonce·current row version·현재 세대·
검증 stage incarnation·모든 hash/lineage/완전성·허용 공개 의도를 재확인한다. renewal로 version이 바뀌었다는 이유만으로
같은 epoch의 정상 외부 응답을 버리지 않으며 old epoch를 새 권한으로 승격하지 않는다.
Book latest Analysis가 참조하는 Revision과 pair가 일치해야 한다. publishAsLatest=false면 결과만 공개·현재 pair 유지다.
Ledger-only latest 요청이 기존 A1을 어떻게 유지/해제할지, 동시 import/다른 재처리의 latest 경합 정책은 미확정이다.
마지막 commit 승자·startedAt 순서·implicit pointer rewind를 편의로 채택하지 않는다(WF-G04).

Record 반영 뒤 Analysis/lineage/ACK 저장 실패면 전체 rollback한다. 최종 receipt는 commit 전 provisional이다.
Existing은 같은 reprocessing/attempt·child/source/target/result pair·원 decision 전체가 맞는 경우만 인정한다.
같은 resultHash만으로 다른 source/attempt를 성공 처리하거나 절반만 재발행하지 않는다.

## 실패·취소·UNKNOWN

| 사건 | 영속 처리/기존 공개 결과 |
|---|---|
| 준비/검증 실패·known-abort | 전용 FinishFailure가 Record Run 실패·logical active 종료·모듈 cleanup intent를 원자 저장. R1/A1과 현재 pair 유지 |
| 사용자 explicit 취소 | 원자 CAS로 공개와 경쟁. 취소 선행이면 Run CANCELLED·child 차단/cleanup, 공개 선행이면 COMPLETED/결과 유지 |
| Book/Account/Session 영향 삭제 | Record의 해당 scope 차단/세대 우선. 새 공개 금지·영향 private 결과도 삭제 closure에 포함 |
| DB commit UNKNOWN | 원 logical/fence·publication receipt·두 child·Run/pair·outbox를 권위 있게 조회/조정. SELECT miss로 rollback 추정 금지 |
| Compute create / grant UNKNOWN | 각 최초 key/frozen body/token·expected revision·cutoff 보존. 새 key로 미접수 추정 금지 |
| crash/lease loss | 승인된 checkpoint부터 fresh current claim으로 재개. 원 intent/시간/budget 유지, callback 밖 capability 재사용 없음 |

UNKNOWN 해소 전 private 자원을 orphan으로 지우거나 Run 실패·새 attempt를 만들지 않는다. commit 성공인데 ACK가 실패한 상태도
known-abort와 다르다. cleanup은 동일 자원 adoption/삭제 reservation과 unresolved 외부 write를 검증한다.
브라우저 abort는 explicit cancel이 아니며 사용자 취소가 raw/기존 Revision 삭제를 뜻하지 않는다.
Analysis 내부 차단의 public 상태 투영은 AP05·기존 wire와 별도 판정한다.

## ACK와 결과 수명의 열린 조건

prepare/custody는 PERSISTED가 아니다. 두 child의 실제 공개 decision과 ACK Outbox를 같은 최종 Tx에 저장하고 commit 뒤 전송한다.
원 key/body·persistedAt/discardedAt·payload/hash·attempt/generation/disposition을 고정한다. ACK 실패로 재계산/재발행·R1/A1 복귀를 하지 않는다.
유효 receipt replay/204만 ACK 수신 증거이며, expiry 전 404/409와 pinned expiry 뒤 ACK_RESOURCE_EXPIRED 전송 종료를 구분한다.
전송 종료/ACK receipt는 삭제의 runtime 전체 부재 증거가 아니다.

일반 취소/실패의 아직 current인 completed payload를 DISCARDED_STALE로 ACK하지 않는다. 실제 삭제/과거 attempt는 각 protocol의
정당한 stale proof를 사용한다. Normalization과 Analytics의 stale 조건을 혼용하거나 현재 세대/token을 위조하지 않는다.
취소에 맞는 disposition이 없으면 새 ACK enum을 만들지 않고 현행 제한 수명 cleanup을 따르며, 명시 삭제는 별도 actual absence를 요구한다.

Context ADR-073의 제한된 발행 판단 창 A/새 custody B는 **미채택**이다. window/reserve/실패 code·private 결과 보관 정책을
이번에 선택하지 않는다. terminal payload 최대 PT24H·기존 orphan 상한을 임의 연장하거나 Compute 만료 후 무기한 보관해 공개하지 않는다.
R2 대기 중 A2 지연/재시작·commit UNKNOWN·ACK receipt expiry를 처리할 채택 정책과 실측 없이는 G04/WF-G05가 열린다.
단일 Tx 구조를 상세화한 사실은 복합 runtime의 성공 가능성·수명 정책 채택 증거가 아니다.

## 후속 Context 후보 연결

[ADR-079/WP01~04](../workflow-contract-review.md)에 위 WF-G01/02의 우선안·대안과 consumer gate를 연결했다.
현재 동기 410/422와 durable FAILED/receipt를 함께 저장하는 안·명시 outputs/retry parent·별도 child profile도
미채택이며 active wire/hash·ordinary Session 상태를 바꾸지 않는다. WF-G03~08은 별도 조건으로 유지한다.
