# 물리 후보 리뷰·수용 계획

상태: 문서 설계. 아래는 **전부 미실행 수용 계획**이며 기존 WUC/WFP/WR/WF/TR-ACC의 assertion을 확장한다.
[제품 계약 경계](contract-boundaries.md)의 ADR-082 신규 입력 정책은 채택됐고 wire/consumer·실제 수용은 남아 있으며 [물리 모델](physical-model.md)·[SQL](sql-and-lock-plan.md)은 적용하지 않았다.

## 후보 선택과 대안

| 문제 | 이번 기술 우선안 | 대안/검증 비용 |
|---|---|---|
| 빈 namespace row 직렬화 | profile SHARE 뒤 transaction advisory fence | 영속 fence row 선행 INSERT도 가능하나 slot/lookup FK·임시 row·commit invariant/이력 정리 필요 |
| mixed lookup epoch writer | 단일 권위 profile row·짧은 SHARE·정비 exclusive/fence | 자동 dual epoch 온라인 전환은 별도 alias/coverage/경합 프로토콜 필요 |
| 필수 원장과 진단 | 원장/진단 별도 child relation·역할별 암호화/삭제 | 한 payload에 섞으면30일 정리/동수명 근거·키 수명 검증 비용 증가 |
| root 삭제 뒤 차단 | business root FK 없는 최소 slot/control binding | live Member/Book FK cascade로 조기 소실되면 정책 위반 |
| 원 결과 재현 | typed decision/참조 + lossless encrypted payload | opaque fingerprint/current Run만으로 과거 admission 복원 불가 |

여섯 relation은 물리 후보이지 여섯 Aggregate/공통 BaseReceipt/Workflow engine이 아니다. 실제 측정/DB history로 더 작은 구조가 타당하면 의미/원자성을 유지하며 조정한다.

## 미실행 사례

| 기존 수용 범위 | 실행 때 확인할 사례 |
|---|---|
| WFP-P03/P11/P12·WR-DRAFT-03~09 | row 없는 key의 두 동시 admission·동일/다른 descriptor·unique와 advisory 충돌·같은202/기록실패/No-Run 복구 |
| 같은 admission 범위 | slot 생성/lookup/ledger/필수 binding 중 하나 실패 시 전체 rollback·미완성 slot 없음·NULL/0/손상 명시 오류 |
| WFP-P06~09·TR-ACC-DELETE | 삭제 commit 후 전환 전 live key로 다른 Book 접수 불가·retirement 중 payload/예약/checkpoint 무공백 |
| 같은 삭제 범위 | FK child/slot 삭제 순서·root Member/Book purge 뒤 control 유지·Raw-only 보존·No-Run Run count 제외 |
| control/restore·WF-G08 | overlap/remediation·유효 blocking 집합/anchor 변경·미완료/FAILED expiry 금지·control 조기 purge 금지 |
| WFP SQL/인계 | profile SHARE vs정비 UPDATE·KEY SHARE 대용 금지·old cached epoch writer·shadow 미완성/activation UNKNOWN |
| 같은 SQL/인계 범위 | 실제 advisory64 충돌의 보수 직렬화·멀티 key 실제 lock 정렬·session lock 미사용·pool/외래 Tx 방지 |
| WFP-P06~09·ADR-0001 | lease/renew/version/phase·CAS0/오류/panic·commit 응답 유실·원 effect receipt·key 해제/재접수 ABA |
| WFP SQL/운영 | index parameter/predicate·EXPLAIN/heap/bounded rows/Close·global profile row 비용·잠금 timeout/종료 |
| WR/WF/consumer | 새 profile closed/시각/byte 후보의 schema/decoder/relay·canonical hash/legacy 보존·원 receipt와 현재 authority |

새 public Scenario ID를 만들거나 계획을 실행 결과로 표기하지 않는다. 정확 기존 Then은 [기존 수용 지도](review-and-acceptance.md)를 따른다.

## 구현 전 필요한 산출물

Run/legacy ID의 정확 FK·control/carrier 실제 schema·work/checkpoint 수명·필수 NOT NULL/CHECK/unique/index와 사용자 DB history/checksum을 확정한다.
slot LIVE↔payload presence 같은 cross-row 불변식은 단순 FK만으로 완성되지 않는다. bound Store/DB 권한·같은 Tx·실제 오류/경합 수용으로 검증한다.
crypto primitive/KMS/byte envelope·namespace lock key-space/벡터·backup/RPO/control coverage·정비 삭제 SLA도 필요하다.
현재 운영/개발 DB에 DDL·수동 데이터 보정·baseline/repair를 수행하지 않는다. Core TR writer 중단/단일 쓰기 인계와 명시 구현 범위 전환을 따른다.

## 채택 범위 리뷰·격리 검증 계획

[현재 request profile 정책](../workflow-request-profile.md)은 canonical 입력·상한을 채택했다. [과거 리뷰](../workflow-request-profile-review.md)의 hash/DTO 관측을 보존하며 실제 wire/hash·HTTP 수용은 남아 있다.
[SQL 검증 계획](sql-verification-plan.md)은 기존 Runner와 disposable integration schema에서 확인할 advisory/profile/FK/전환/ABA·수명 기술 assertion을 구체화한다.
실제 source/실행은 추가하지 않았고, synthetic 기술 결과를 current authority/모든 writer·삭제 count/actual absence·업무 수용으로 확장하지 않는다.
