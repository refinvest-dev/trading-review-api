# source 리뷰·기존 수용 계획 연결

상태: 문서 검토/기술 우선안. 아래 assertion은 **모두 미실행**이며 신규 public acceptance ID·상태/API를 만들지 않는다.
정책의 명시 채택과 SQL/HTTP/동시성·운영 수용은 구분한다.

## source와 설계 반영

| source | 확인/반영 |
|---|---|
| [ADR-081 정본](https://github.com/refinvest-dev/context/blob/0f089d1a317466e8df635e6a48eb5b0ff7d593d6/docs/TRADING_REVIEW_REPROCESSING_RECEIPT_RETENTION.md) | Book/P30D/control+P180D·명시 삭제·예약 공백 금지·최소 차단의 비조회/비payload 의미 유지 |
| [ADR-080](https://github.com/refinvest-dev/context/blob/0f089d1a317466e8df635e6a48eb5b0ff7d593d6/docs/TRADING_REVIEW_REPROCESSING_POLICY.md) | owner namespace·원 admission/현재 View·정확 binding·UNKNOWN·No-Run 자격 유지 |
| [admission DRAFT](https://github.com/refinvest-dev/context/blob/0f089d1a317466e8df635e6a48eb5b0ff7d593d6/docs/TRADING_REVIEW_REPROCESSING_ADMISSION_CONTRACT_DRAFT.md) | No-Run422/기존 Run 오류 code 분리 유지. 이번 작업은 wire/schema 수정 없음 |
| [ADR-0001](../../adr/0001-transaction-bound-capabilities.md) | Tx-bound 소비 능력·같은 실제 Tx·rollback/UNKNOWN·외부 I/O 분리 |
| [기존 WFP graph](../workflow-persistence/sql-locks-and-acceptance.md) | 새 public command만의 namespace 선행을 receipt 전환/해제 writer에도 적용. 전체 SQL graph 입증은 별도 |
| [기존 삭제 실행](../workflow-deletion-storage/execution-and-checkpoints.md) | queue/plan/I/O/finish 유지. 부모 잠금 안에서 key 잠금 추가 금지·새 key-first Tx로 재진입 |
| [Go Runner 기준 source](https://github.com/refinvest-dev/trading-review-api/blob/7bcabc08cce9f772398deca69ed504a6269d3a12/internal/platform/database/runner.go) | Scope Exec/Scan·수명 검사와 업무 bound 계약 구분. bounded page/Close 능력을 pool로 우회하지 않음 |

기존 graph의 첫 줄은 이번 예약 mutation 범위에서 보완했다. 기존 parent-first Worker 전체를 무조건 key 선행으로 바꾼다는 뜻은 아니다.
namespace를 실제 건드리는 전환/해제는 선행 key 잠금, 단순 계획/queue claim은 별도 짧은 Tx다. FK/trigger·물리 동일 row는 전체 검증이 필요하다.
다른 DRAFT/child/private 수명·Analytics actual absence/authority는 문서 연결만으로 채택/해소되지 않는다.

## 미실행 assertion과 기존 연결

| 기존 범위 | 이번 설계에서 추가로 확인할 assertion |
|---|---|
| WUC-05/09~12·WFP-P03/P11/P12·WR-DRAFT-03~09 | 진단30일 만료 뒤에도 descriptor/필수 witness·원202/기록실패/No-Run 비교·replay 유지, reason/parent 불변 |
| 같은 admission 범위 | 동일 key·다른 Book/profile 우회 불가. 현재 foreign/삭제 오류 우선, retired 과거 scope 비노출 |
| WUC-01~04·TR-ACC-DELETE-001~008/011 | 삭제 commit 직후 아직 live 표현인 slot도 다른 Book admission을 차단. 원 scope/현재 target 두 Guard의 안정 순서 |
| WFP-P03/P06~09·DELETE-009~014 | 부모→key 역순 금지·queue-only claim과 key-first 실행 분리. 전환 중 payload 제거/예약/checkpoint 중 하나 실패 시 전체 rollback |
| 같은 삭제 실행 범위 | key 누락·미완성 NULL·CAS0 원인 구분. 원 slot identity/claim/version/control revision 불일치 시 정리 불가 |
| WFP-P06~09·DCTRL-R05~10 | 부분 DB 제거 뒤 외부 정리 실패/재시작·late write·공유 자원 adoption·실제 부재 전 완료 금지 |
| 같은 control 범위 | 미완료/FAILED·anchor 미정은 만료 불가. 일반 retry/replay/renew는 anchor/30일 연장 불가 |
| 같은 control 범위 |180일 직전/경계/직후·복구 anchor revision 변경·post-lock 현재 시각·해제와 신규 unique insert 경합 |
| WFP-P03/P06~09 | 해제/재접수로 row version이 같아도 옛 incarnation Worker가 새 예약을 정리하지 못함. 보호 key 회전도 동일 namespace 유지 |
| WFP-P11/P12·ADR-0001 | commit 응답 유실/UNKNOWN·원 효과 receipt 복구. SELECT miss로 rollback/새 key 결속 금지 |
| TR-ACC-DELETE·WR/WF 기존 수용 | Raw-only retained 원장 보존·No-Run Run count 제외·관련 명시 삭제 우선·필수 witness 손실의 명시 오류 |
| WFP SQL/인계·WF-G08 | bounded page/cursor/Close·heap 한계·FK/cascade/root purge 뒤 control lookup·counter/legacy 결손·backup quarantine/RPO·단일 writer |

정확 기존 Then/source는 [Workflow](../workflow/review-and-acceptance.md)·[WFP](../workflow-persistence/sql-locks-and-acceptance.md)·
[삭제](../workflow-deletion-storage/review-and-acceptance.md)에서 확인한다. 표는 그 계획의 확장 연결이지 실제 테스트 실행 결과가 아니다.

## 물리 설계·구현 전 남은 산출물

| 산출물 | 통과 기준 |
|---|---|
| profile별 최소 descriptor/witness/진단 분류 | 손실 없는 비교/원 decision 재현·크기 상한·필수 witness 동수명·No-Run과 Run 참조 구분 |
| key/control 보안 표현 | owner namespace 유일성·회전 중 구/신 충돌·원 key 로그 금지·삭제 root 없이 lookup·최소 권한/복원 가용성 |
| table/FK/index/trigger·SQL 후보 | root cascade로 예약 조기 소실 금지·같은 실제 Tx·전환/해제의 conditional DML·bounded access/실제 잠금 순서 |
| 실제 SQL 수용 | 모든 writer 경합·ABA/anchor 변화/UNKNOWN·FK/unique 경합·EXPLAIN/메모리·rollback 원자성 |
| 운영 복구 | 권위 control coverage·backup/RPO·키 custody·quarantine/actual absence·Core TR writer 중단/Go 인계 |

이번 작업은 이 기술 우선안과 검증할 경계를 정리한다. 물리 후보/구체 코드 명칭은 후속 검토로 확정하며 실제 업무 구현 전환은 명시된 범위를 따른다.

## 필드·보안 표현 상세 후속

[필드/decision](descriptor-and-decision.md)·[witness/진단](witness-and-diagnostics.md)·[key/control](key-and-control-protection.md)·[codec/legacy](legacy-and-codec.md)를 추가 입력으로 한다.
아래도 기존 WUC/WFP/WR/WF/TR-ACC 수용 계획에 연결한 **미실행** assertion이다.

| 기존 범위 | 추가 검증 |
|---|---|
| WFP-P03/P11/P12·WR-DRAFT-03~09 | 전체 request/full Target/Config 경로·presence·hash와 descriptor 구분·원 admission 종류·지원 codec 왕복 |
| 같은 admission 범위 | nested extension/큰 integer/시각·미문서 동등성·unknown codec를 조용히 버리거나 default/No-Run으로 변환하지 않음 |
| WFP-P06~09·TR-ACC-DELETE |30일 진단 정리 뒤 필수 witness/감사/비교 유지·source 명시 삭제 우선·retired marker에 원 payload 없음 |
| WFP SQL/인계·WF-G08 | tag framing/collision·capsule 치환/권한·root purge 뒤 control·epoch 전환 중 모든 writer fencing·shadow/UNKNOWN·복원/키 소실 |

현재 nested schema의 허용 extension·시간 값 동등성·정확 byte/cardinality 상한은 관련 Context/producer/consumer 명세와 확인해야 한다.
이번 문서가 새400/상한·crypto primitive/운영 자동 회전·기존 fingerprint의 소급 복원을 승인하지 않는다. 물리 제약/SQL 검토와 실제 수용은 남아 있다.

## 물리 설계 후속

[계약 경계](contract-boundaries.md)·[relation/FK/index](physical-model.md)·[SQL/잠금](sql-and-lock-plan.md)·[물리 수용 계획](physical-review-and-acceptance.md)을 이어 읽는다.
receipt mutation에 기술 profile SHARE가 namespace보다 선행하며, 빈 key는 transaction advisory fence의 우선안으로 구체화했다.
기존 WUC/WFP/WR/WF/TR-ACC에 실제 profile/advisory/unique/FK·CAS/해제/복원 경합을 연결했다. 모두 미실행이며 새 SQL/DDL·업무 코드는 없다.
[Context ADR-082 신규 입력 정책](../workflow-request-profile.md)은 채택됐고 wire/consumer·실제 수용은 별도다. 현재 schema/legacy hash·ADR-080/081 보존 정책은 이번 문서 작업으로 바꾸지 않는다.
