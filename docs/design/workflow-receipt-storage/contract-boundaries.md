# 제품 계약과 물리 설계의 경계

Context [ADR-082](https://github.com/refinvest-dev/context/blob/a3b474524c5b17152f8463005dc08147bc374b11/docs/DECISIONS.md#adr-082--reprocessing-request-validation-profile)·[정본](https://github.com/refinvest-dev/context/blob/a3b474524c5b17152f8463005dc08147bc374b11/docs/TRADING_REVIEW_REPROCESSING_REQUEST_PROFILE.md)은2026-11-16 채택됐다.
[Go 적용 지도](../workflow-request-profile.md)를 먼저 읽는다. 신규 profile 원칙·상한과 [후속 wire/consumer 설계](../workflow-request-wire-contract.md)는 확정됐다. 실제 runtime/consumer 수용·활성화는 별도다.
기존 DRAFT YAML/active API·shared/legacy·canonical hash·ADR-080/081은 이번 문서 작업에서 변경하지 않았다.

## 확정 정책과 저장 구현

| 정책 | 저장/Tx 경계 |
|---|---|
| 새 profile closed nested·무손실/presence | 원 profile의 합법 extension/descriptor를 새 decoder로 버리지 않음 |
| UTC Z·0 fraction 생략/비영6자리 Config 입력 | 기존/legacy 문자열을 timestamptz·UTC 변환으로 재작성하거나 기존 hash를 바꾸지 않음 |
| body1MiB/depth16·문자열/map 상한 교집합 | 모든 row/암호문/witness 상한이 아님. 기존200자/UTF8 byte·원 grammar 구분 |
| int32 저장 편의 제한 배제 | 기존 양수/안전 integer를 손실 없이 수용하는 저장 타입/codec 검증 |
|400/413/415와 business admission 분리 | 형식/예산/encoding 거절로 새 Run/원장을 만들지 않음. 기존 key/decision/UNKNOWN을 해제하지 않음 |

request profile·저장 codec·crypto epoch·위임 인증 profile은 별도다. 한 축 변경으로 owner+operation namespace/원 decision 결속을 바꾸지 않는다.
물리 table/FK/index 우선안과 입력 정책의 실제 활성화는 별도다. [물리 모델](physical-model.md)·[SQL/잠금](sql-and-lock-plan.md)은 여전히 미실행 후보다.

## 손실 없는 자료와 물리 상한

원장에는 [필드 명세](descriptor-and-decision.md)·[witness 분류](witness-and-diagnostics.md)의 필수 의미를 보존한다.
bytea 후보는 JSON 숫자/presence·암호 경계이며 codec 검증을 대체하지 않는다. DB는 암호문 안의 enum/pin을 검사하지 못한다.
wire 상한을 varchar/int32·jsonb 정규화·bytea truncate로 임의 강제하지 않는다. 원 document/hash/codec 의미와 legacy를 보존한다.
저장 byte CHECK는 실제 plaintext/envelope overhead·필수 witness 동수명/별도 자료·legacy inventory를 검증해 DDL에서 구체화한다.
새 body1MiB를 모든 저장 row/witness/object 상한으로 복사하지 않는다. bounded page/Decode·필수 witness 수명은 별도 설계다.

## 적용 전 조건과 기존 관측

1. [확정 wire 설계](../workflow-request-wire-contract.md)의 고정 profile·closed Request*·safe code/trace/cache·encoding/400·413·415와 public relay502/504를 실제 adapter/consumer에 연결한다.
2. 실제 caller/legacy·producer/DTO/hash·Core/Web/Compute 소비자와 bounded 수신/파싱·메모리/HTTP를 검증한다.
3. 명시 구현 범위 안에서 codec/Store·업무 HTTP/Worker를 구현하고 정확 DB FK/history·전체 writer/UNKNOWN/복원 수용과 운영 인계를 별도 확인한다.

[과거 source 리뷰](../workflow-request-profile-review.md)·[예산 관측](../workflow-request-budget-review.md)의 같은 instant hash 차이·terms/body 교집합을 적용 근거로 유지한다.
synthetic 구조/byte 관측은 실제 caller/HTTP/메모리 증거가 아니다. [격리 SQL 계획](sql-verification-plan.md)도 아직 실행하지 않았다.
원 정책/수치는 재승인하지 않으며 문서/기존 CI 성공으로 업무/운영 수용을 완료했다고 하지 않는다.
