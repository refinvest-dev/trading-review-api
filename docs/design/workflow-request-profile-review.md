# ADR-082 채택 범위 리뷰 연결

> **후속 채택(2026-11-16):** [ADR-082 확정 정책](workflow-request-profile.md)이 현재 기준이다.
> 아래 ADR-082의 미채택·권고·수치 보류/int32 후보는 검토 당시 기록이다. 원 관측/고정 source는 보존하며 현재 정책을 덮어쓰지 않는다.
> 신규 profile 원칙·상한·압축 미지원/400·413·415는 채택됐고, 정확 wire/consumer·실제 검증/활성화는 별도다.

상태: **채택 전 검토**, 2026-11-16. Context [PR](https://github.com/refinvest-dev/context/pull/77)·[고정 리뷰](https://github.com/refinvest-dev/context/blob/e02efc6f9d56ae9e9f405f713a6cd42028203adc/docs/TRADING_REVIEW_REPROCESSING_REQUEST_PROFILE_REVIEW_DRAFT.md)·
[수정 후보](https://github.com/refinvest-dev/context/blob/e02efc6f9d56ae9e9f405f713a6cd42028203adc/docs/TRADING_REVIEW_REPROCESSING_REQUEST_PROFILE_DRAFT.md)를 따른다. ADR-082는 미채택이며 업무 구현/SQL 실험을 시작하지 않는다.
ADR-080/081의 확정 namespace·원 admission/No-Run·Book/P30D/control+P180D는 유지한다.

## 이번 리뷰의 결론

| 권고 구분 | 내용 | Go 영향 |
|---|---|---|
| 채택 권고 | 새 재처리 profile의 closed nested·무손실/strict/presence·형식/자원 오류와 business decision 분리 | 현재 shared/legacy schema를 서버만 축소하지 않음. 승인 전 새 오류/codec 적용 없음 |
| 시각 수정 권고 | 새 profile 입력은 UTC Z·fraction0 생략/비영6자리로 고정하는 방향 | time.Parse/UTC/Format으로 원 Config를 조용히 다시 직렬화하지 않음 |
| 수치 채택 보류 |1MiB/depth16·문자열/zone/terms 크기·int32 upper bound | inventory/decoder/consumer 근거와 오류 registry 확정 전 임의 runtime/DB 제약으로 복사하지 않음 |

request profile·crypto epoch·저장 codec·인증 위임 profile은 별도다. Core/Gateway 중계 경로만 달라졌다고 같은 요청을 다른 namespace로 만들지 않는다.
table/FK/index의 기술 우선안과 제품 profile 채택도 별개다. [물리 설계](workflow-receipt-storage/physical-model.md)·[SQL 계획](workflow-receipt-storage/sql-and-lock-plan.md)은 실행 전 후보다.

## 기존 hash와 DTO에서 확인한 차이

기존 Compute 순수 hash 함수에 원 fixture/변형 Config를 전달했다. 원 expected hash 일치, 동일 instant의 offset·zero fraction 표기2종에서 hash 불일치, object key 순서 동등성을 확인했다.
기존 Pydantic2.13.4 DTO 왕복6사례에서는 `.000000Z`가 `Z`로, `.1Z`가 `.100000Z`로 변했다. offset 표기는 유지됐다.
source route는 이 JSON projection 뒤 identity를 검사한다. 따라서 새 hash/원 inputIdentity·expectedInputHash·fingerprint를 한쪽만 보정할 수 없다.
추가 nested field는 DTO에서 거절됐고 minimums의2^31은 DTO/hash에서 허용됐다. 이 관측이 새 제품 maximum·실제 Metric 실행·모든 배포 버전의 보장은 아니다.
고정 source/정확 관측과 범위는 Context 리뷰와 [engineering 기록](../../engineering/WORKFLOW_REQUEST_PROFILE_REVIEW.md)을 따른다.

## 계층별 적용 경계

| 계층 | 후속 구현 시 지킬 것 |
|---|---|
| inbound | profile별 strict DTO/원 presence·정확 byte/depth/precision 검사. 일반 parser가 받아들였다는 사실만으로 profile 승인하지 않음 |
| application | typed intent/facts/decision 분리·원 Config/실행 pin 보존. same-key 원 profile/receipt 우선과 현재 authority/Guard 유지 |
| domain | 순수 New/Restore/private validate·복사 snapshot. time.Now/current defaults·JSON/KMS 의존 없음 |
| Compute adapter | 확정 protocol의 동일 Config projection/hash·inputIdentity/fingerprint 결속. DTO 재직렬화로 달라지는 case를 producer/consumer 경계에서 검증 |
| persistence | 원 document/hash/codec 의미 보존. timestamptz 변환·varchar/int32 타입 편의로 제품 입력을 변형하지 않음 |

신규 canonical 입력 제안은 library가 우연히 내보내는 모양이 아니라 명시 protocol이어야 한다. 기존 profile/legacy에 자동 적용하거나 source/result timestamp 규칙을 Config에 일괄 복사하지 않는다.
원 hash·decision 근거가 불명하면 새202/No-Run·ID0·default로 복구하지 않는다. 일반 Reader는 repair/새 비교 profile 이관을 수행하지 않는다.

## 다음 결정과 검증 범위

먼저 Context의 채택/수정/보류 범위를 결정한다. 그 뒤 필요한 profile 식별/YAML/registry·canonical 입력 vectors·Core/Web/Compute consumer를 정합화한다.
정확 상한은 업무 admission 활성화 전에 확정해야 하며 보류를 무제한 허용으로 구현하지 않는다.
[격리 SQL 검증 계획](workflow-receipt-storage/sql-verification-plan.md)은 정책 수치와 독립된 기술 성질을 다루지만 현재는 계획뿐이다.
실험 구현 범위가 명시되면 기존 Runner와 disposable schema로 검증한다. 기술 결과를 실제 Guard/삭제 count/전체 writer·운영 인계의 증거로 확대하지 않는다.

## 요청 예산 후속

[예산 조합 검토](workflow-request-budget-review.md)·[기록](../../engineering/WORKFLOW_REQUEST_BUDGET_REVIEW.md)은 기존200자/UTF8 bytes·terms4096/본문1MiB·depth 단위를 구분한다.
8개 예제·synthetic 큰 요청2개가 구조 검사를 통과했지만 실제 caller/registry/hash·HTTP/메모리 수용은 아니다.
int32는 저장 타입 때문에 별도 제품 제한을 추가하지 않는 방향을 권고한다. 정책 채택은 명시 결정 대기이며 수치는 아직 후보다.
