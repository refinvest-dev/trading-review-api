# Analysis 설계 통합 리뷰 기록

상태: **문서·source 정합성 리뷰**. 2026-11-12 기준이며 업무 runtime/SQL·운영 데이터 감사가 아니다.
Go `ca1d1c8f3cce90bb315a896d2b0ce306c45770a5`, Context `d6eb79cb7b4308b21e2787c3387955476f29a78c`, Core `3eb596eda23c94ec883ade2b34f694988d364b6a`, Compute `113b0e20b6d660c55ac4a7f3eb00ad10eb9ac963`, integration `171834cce4e42ed2fe6e3960d3849f8a37522c1c`, Web `9354dfe321ee8543c10e0914249f06d6643ca6db`를 고정했다.
[통합 판정표](../docs/design/analysis-decisions.md)가 후속 작업 진입점이다. 제품 정본과 정책 채택은 Context가 소유한다.

## 범위와 판정

Analysis Domain·Use Case/C/Q/Result·API 매핑·Context AP01~06/HTTP 초안·저장/Tx·AW01~11·APC-P01~15를 대조했다.
기존 AND 18개·AUC 22개·Context AR 16개·AST 24개·AWR 28개·APC 16개는 **계획**이다.
이 수를 실행 성공·서로 중복 없는 수용 범위·설계 완성도 비율로 해석하지 않는다. 이번에 새 semantic 계획 namespace를 추가하지 않는다.

| 리뷰 ID | 확인한 점 | 문서 조치·판정 | 기존 수용 계획 연결 |
|---|---|---|---|
| AIR-R01 | 저장 상세 graph는 logical fence→Run이나 경로 요약은 Run/claim | 요약도 logical fence→Run→Dispatch로 수정. 실제 deadlock 재현은 아님 | AST-A10, APC-A03/A06/A11 |
| AIR-R02 | 초기 Domain RunStore의 신규 Insert/Update 설명이 전용 원자 능력을 생략 | standalone Insert 금지·Admit/BindOnce/FinishFailure/Publication 경계를 명시. 일반 Update는 terminal FAILED도 제외 | AUC-A04, APC-A04/A05/A11 |
| AIR-R03 | AUC-09 공개 요약에 logical success binding·Dispatch 완료가 빠짐 | 필요 logical fence를 Run 앞에 두고 공개 원자 묶음을 명시. 기존 APC-P13 의미에 맞춤 | AND-A15, AST-A13/A14, APC-A03/A11 |
| AIR-R04 | ingress registry가 아직 없다는 초기 문구와 후속 HTTP DRAFT의 존재 | 채택/운영 부재와 초안 존재를 구분. 과거 조사 SHA/정적 증거는 변경하지 않음 | Context AR-G06, AUC-A01 |
| AIR-R05 | Worker의 version 요약과 P08 renew/release의 queue-only 표기가 모호 | 원 claim epoch/nonce와 current row version 구분·parent 필요 여부에 따른 lock 경계 명시 | AWR-A05/A14, APC-A06/A07 |
| AIR-R06 | admission preflight key 조회가 최종 replay 판정처럼 읽힐 여지 | 원 pin 복구용 읽기이며 최종 동일 Tx Guard 뒤 semantic Compare임을 명시 | AUC-A02~04, APC-A02 |
| AIR-R07 | Domain의 기존 입력 선준비안과 최신 durable 준비 경계 | 현재 Domain New/Restore가 phase-aware absent binding을 이미 반영함을 확인. 새 변경 없이 AT-T01로 연결 | AND-A01/A04, AUC-A05, AWR-A02~04 |
| AIR-R08 | 각 UNKNOWN·보관 창·effect/current·stage·ACK의 완료 주장 | AT-T03~07에서 기존 계약/기술 후보·검증 대기를 구분. 새로운 replay 보장·ACK 사유/TTL 없음 | AND-A14, AWR-A07/A12/A17/A21~24, APC-A08~12 |
| AIR-R09 | Raw-only·actual absence·private source·권위/인계 공백 | AT-T07~09로 모아 후속 Workflow 입력으로 유지. Normalization-only 삭제 계약을 Analytics로 확장하지 않음 | AND-A17/A18, AWR-A23/A25~27, APC-A13/A16 |

AIR-R01~06은 문서의 불일치/생략·경계 명확화다. 기존 Core/Compute의 runtime 버그·정보 유출/삭제 실패를 재현한 결과가 아니다.
AIR-R07~09는 이미 있는 조건의 통합 판정이다. AT-T01~09는 새 제품 정책/아키텍처 ADR의 채택 선언이 아니다.

## 기존 근거와 증거 경계

| 근거 | 고정 범위·이번에 확인할 점 |
|---|---|
| [Context ADR-072/078](https://github.com/refinvest-dev/context/blob/d6eb79cb7b4308b21e2787c3387955476f29a78c/docs/DECISIONS.md)·[서비스 경계](https://github.com/refinvest-dev/context/blob/d6eb79cb7b4308b21e2787c3387955476f29a78c/docs/TRADING_REVIEW_SERVICE_BOUNDARY.md) | 기존 Go 분리/HTTP·TR만 같은 DB·Core writer 중단과 AP 미채택 구분 |
| [Analysis acceptance DRAFT](https://github.com/refinvest-dev/context/blob/d6eb79cb7b4308b21e2787c3387955476f29a78c/docs/TRADING_REVIEW_ANALYSIS_CONTRACT_ACCEPTANCE_DRAFT.md) | AR-G01~08·기존 16개 미실행 계획. 오래된 단계별 상태는 해당 pin의 기록 |
| [Go Domain/Use Case](https://github.com/refinvest-dev/trading-review-api/blob/ca1d1c8f3cce90bb315a896d2b0ce306c45770a5/docs/design/analysis-domain/README.md)·[저장](https://github.com/refinvest-dev/trading-review-api/blob/ca1d1c8f3cce90bb315a896d2b0ce306c45770a5/docs/design/analysis-storage/README.md) | 이전 input-first안 보완 여부·RunStore 요약·전체 graph와 요약 표의 일치 |
| [Go Worker](https://github.com/refinvest-dev/trading-review-api/blob/ca1d1c8f3cce90bb315a896d2b0ce306c45770a5/docs/design/analysis-worker/README.md)·[Port/SQL](https://github.com/refinvest-dev/trading-review-api/blob/ca1d1c8f3cce90bb315a896d2b0ce306c45770a5/docs/design/analysis-persistence/README.md) | AW/APC의 epoch/version·원 intent/effect/current·원자 실패/공개·private/actual absence 조건 |
| [AST source 10건](../docs/design/analysis-storage/review-and-acceptance.md)·[AWR source 10건](../docs/design/analysis-worker/review-and-acceptance.md)·[APC source 8건](../docs/design/analysis-persistence/sql-locks-and-acceptance.md) | Core/Compute 원 source의 제약은 기존 SHA 기준 기록으로 재사용. 새 runtime 실험/운영 감사로 승계하지 않음 |
| [이전 Import 전파 증적](IMPORT_CONTRACT_PROPAGATION_REVIEW.md) | 해당 snapshot/source SHA의 검사·smoke만 유효. 최신 Analysis 수용/E2E로 승계하지 않음 |

[Go #53](https://github.com/refinvest-dev/trading-review-api/pull/53) 병합과 Go main `ca1d1c8f3cce90bb315a896d2b0ce306c45770a5`를 확인했다.
Context/Core/Compute/Web/integration의 checkout은 각각 위 pin이며 기존 사용자 변경·환경 파일은 보존한다.
Core의 [최신 Context snapshot #131](https://github.com/refinvest-dev/core-api/pull/131)은 조사 시 open이다.
이번은 Go 문서 변경이므로 새 snapshot·최신 cross-repository sync/E2E 성공을 주장하지 않는다. 과거 #129 미병합 문구는 해당 조사 기록으로 유지한다.

## 실제 검사와 미실행

로컬에서 전체 Markdown 155개·상대 링크 959개, 변경 문서의 상대 링크 316개·anchor 8개·고정 source 경로 37개와
fence/공백·문서 변경 범위·보존 파일 검사를 통과했다. 고정 source 경로 확인은 semantic 동작 검증이 아니다.
commit 뒤 Go PR CI 결과는 PR check/run으로 확인하며 기존 Runner/아키텍처 CI 성공을 새 Analysis 업무 수용으로 기록하지 않는다.
이번에 Go business source·migration·Context OpenAPI/fixture·Core/Compute/Web source·DB/environment를 변경하지 않는다.

AND/AUC/AR/AST/AWR/APC의 semantic 계획·새 Go SQL/DDL/EXPLAIN·authority/write 선형화·UNKNOWN/동시성·부하·
실제 Analytics remote absence·신규 Worker drain/join·운영 inventory/history·DB 인계/복구·업무 E2E는 미실행이다.
기존 정적 예제 성공은 실제 caller/issuer·consumer 수용·제품 후보 채택·private pair 수명 또는 삭제 완료의 증거가 아니다.

## 다음 작업

Workflow 삭제·복합 재처리의 모듈별 상태 소유권·Domain/Use Case·C/Q/Result·참여 capability를 상세화한다.
Workflow 자체 Aggregate/Workflow Engine 없이 Record DeletionRequest/ReprocessingRun과 Analysis checkpoint를 조율하고,
공통 lock graph·request-time count·actual absence·private R2 source/최종 pair·UNKNOWN/ACK 수명 조건을 연결한다.
외부 정책 차이는 Context 후보로 먼저 정리한다. 일반적인 후속 요청을 Store/HTTP/Worker·migration 구현 승인으로 확대하지 않는다.
