# 재처리 receipt 저장·전환·정리 설계

상태: **구현 전 기술 우선안**, 2026-11-15. 채택된 ADR-080/081을 Record의 저장/Tx 경계에 연결한다.
기간·동일 namespace 차단·삭제 우선은 확정 정책이며 재승인 대상이 아니다. 물리 SQL/DDL·cleanup·업무 구현/운영 활성화는 추가하지 않는다.
제품 정본은 [수명 정책](https://github.com/refinvest-dev/context/blob/0f089d1a317466e8df635e6a48eb5b0ff7d593d6/docs/TRADING_REVIEW_REPROCESSING_RECEIPT_RETENTION.md)·[재처리 정책](https://github.com/refinvest-dev/context/blob/0f089d1a317466e8df635e6a48eb5b0ff7d593d6/docs/TRADING_REVIEW_REPROCESSING_POLICY.md)이다.
No-Run의 wire는 [admission 연결](../workflow-admission-contract.md)을 따른다. 새 endpoint/오류 code/Run 상태는 만들지 않는다.

## 읽는 순서

| 문서 | 결정할 기술 경계 |
|---|---|
| [모델·소비 능력](model-and-ports.md) | Record 소유 namespace 예약·원장/진단/차단 역할·Reader/Store·incarnation |
| [Tx·예약 전환](transactions-and-retirement.md) | key-first 잠금·삭제 직후 차단·원장 purge와 예약의 무공백 전환 |
| [cleanup·재시작](cleanup-and-recovery.md) | bounded 작업·독립 claim/version·30일 정리·CAS/UNKNOWN·부재 증거 |
| [키 해제·복원](restore-and-key-release.md) | control anchor/180일·동시 재접수·ABA·quarantine/복원 |
| [리뷰·수용 연결](review-and-acceptance.md) | 기존 WUC/WFP/TR-ACC 연결·미실행 assertion·물리/보안 gate |
| [검토 기록](../../../engineering/WORKFLOW_RECEIPT_STORAGE_REVIEW.md) | 기준 source·실제 검사·검증 한계 |

## 확정 정책과 이번 기술 우선안

| 구분 | 내용 |
|---|---|
| 확정 | 최소 원장은 Book 수명, 관련 명시 삭제 우선. 추가 진단은 최초 영속 decision+P30D |
| 확정 | 삭제 후 최소 차단은 기존 control 완료/복구+P180D. 미완료/FAILED 삭제는 조기 만료 금지 |
| 확정 | owner+operation+key. 다른 Book으로 key를 옮겨 차단 우회 불가. Raw-only의 retained Ledger/Analysis 원장 보존 |
| 기술 우선안 | namespace 예약 header의 유일성을 전환 중 유지하고 민감 원장/진단 payload를 분리해 정리 |
| 기술 우선안 | 별도 queue claim/계획 commit 뒤 새 key-first Tx에서 기존 예약을 잠그고 전환·checkpoint를 원자 처리 |
| 기술 우선안 | slot incarnation·row version·claim epoch/nonce·control anchor revision을 서로 구분해 stale/ABA 방지 |

이는 세 Aggregate/table 또는 공통 BaseReceipt를 강제하지 않는다. Workflow는 기존 Application 조율자이고 Record가 예약/receipt/control을 소유한다.
Analysis는 자기 삭제 증거만 공개 capability로 제공한다. ACK Outbox·public admission receipt를 하나의 공통 수명 모델로 합치지 않는다.
동일 실제 Tx와 [ADR-0001](../../adr/0001-transaction-bound-capabilities.md)을 유지하며 외부 I/O는 Tx 밖이다.

삭제 commit은 접근/late write를 막지만 payload 부재를 증명하지 않는다. 차단 marker는 원 receipt replay용이 아니며 삭제 SLA의 원장/진단 purge를180일 미루는 근거도 아니다.
차단에 허용된 최소 control 정보는 삭제 완료 뒤에도 정책 기간 동안 유지하므로 이를 원 payload 부재와 구분한다. marker 만료를 기다려 삭제를 완료하는 순환 의존을 만들지 않는다.
다음 구현 전 검토는 정확 descriptor/보안 key 표현·물리 제약/FK·전체 writer SQL graph·실제 경합/복원이다. 문서/CI 통과를 해당 수용으로 해석하지 않는다.

## 필드·보안 표현 상세

다음 문서를 모델/전환 설계와 함께 읽는다.

| 문서 | 상세 범위 |
|---|---|
| [descriptor·decision](descriptor-and-decision.md) | 원 request 전체 필드·full Target/Config·presence·verified facts·원 admission |
| [필수 witness·진단](witness-and-diagnostics.md) | 정상 부족 증거·동수명 참조·30일 정리 allowlist |
| [key/control 보호](key-and-control-protection.md) | lookup tag/제한된 capsule·root 독립 control·쓰기 차단 후 회전 |
| [codec·legacy](legacy-and-codec.md) | lossless decode/비교·nested extension·상한/기존 이력 gate |
| [검토 기록](../../../engineering/WORKFLOW_RECEIPT_FIELDS_REVIEW.md) | source 확인·새로 확인한 계약 gap·실제 검사/미실행 |

확정 보존 기간·namespace·No-Run wire는 변경하지 않는다. 보안 표현/정비 회전은 기술 권고이고 crypto/SQL·업무 구현/운영 수용은 별도다.

## 물리 관계·SQL 검토

| 문서 | 범위 |
|---|---|
| [계약 경계](contract-boundaries.md) | Context ADR-082 채택 정책·Go 저장 제약과 실제 wire/consumer/검증의 구분 |
| [물리 모델](physical-model.md) | 여섯 relation의 column/타입·FK/unique/index·payload/control·삭제 순서 후보 |
| [SQL/잠금](sql-and-lock-plan.md) | profile SHARE·빈 key advisory fence·slot/lookup·공통 Guard/control graph·CAS/해제 |
| [물리 수용 계획](physical-review-and-acceptance.md) | 대안/비용·기존 수용 연결·실제 FK/권한/이력/경합 gate |
| [기록](../../../engineering/WORKFLOW_RECEIPT_PHYSICAL_REVIEW.md) | 고정 source/PR·실제 확인과 미실행 |

후보 SQL은 운영 DDL/migration으로 적용하지 않았다. [격리 실험/source](../../../experiments/receiptstorage/README.md)·[실행 기록](../../../engineering/RECEIPT_STORAGE_SQL_SPIKE.md)에서 실제 검증한 namespace/FK/전환/ABA와 남은 한계를 읽는다. ADR-080/081/082·wire 설계는 유지하며 실제 업무/consumer 수용은 별도다.
