# 제품 계약 후보와 물리 설계의 경계

Context [PR](https://github.com/refinvest-dev/context/pull/76)·[ADR-082 DRAFT](https://github.com/refinvest-dev/context/blob/fafdb2bc6a021cb658d5dac7f371b12b08c7d627/docs/DECISIONS.md#adr-082--reprocessing-request-validation-profile)·
[request profile 후보](https://github.com/refinvest-dev/context/blob/fafdb2bc6a021cb658d5dac7f371b12b08c7d627/docs/TRADING_REVIEW_REPROCESSING_REQUEST_PROFILE_DRAFT.md)를 고정 head로 읽는다.
**미채택 권고**이며 현재 DRAFT YAML/active API·canonical hash/legacy를 바꾸지 않았다. ADR-080/081의 확정 사항은 재승인하지 않는다.

## 이번에 구체화한 후보

| 제품 정본에서 정할 내용 | Context 권고 | Go에서 지킬 경계 |
|---|---|---|
| nested 허용 | 재처리 전용 새 versioned profile에서 closed nested. 동적 instrument map은 제한된 key/value map | 현재 schema가 허용한 값을 조용히 버리거나 새400으로 먼저 거절하지 않음 |
| 시각 동등성 | explicit offset RFC3339·0~6자리 소수초·동일 UTC microsecond 비교, 초과 정밀도는 거절 | 현재/legacy hash를 truncate·재계산하지 않음. producer canonical Config 일치 검증 필요 |
| body/depth |1MiB/depth16 권고 수치 | 미채택. 정확 ingress/decoded byte·bounded memory·오류 registry 확인 전 runtime 설정으로 적용 금지 |
| 문자열/map/integer | source ID/version 등256UTF8 bytes·zone128·terms4096 entries·minimums int32 양수 권고 | inventory/consumer 근거 대기. opaque legacy 보존·전체 body 예산과 함께 검증 |
|400/413 | 형식/상한 거절은 Run/No-Run receipt 생성 없음 | 현재 DRAFT에 없는413/status/code를 서버만 구현하지 않음 |

새 request profile·저장 codec·crypto epoch·위임 인증 profile은 별도다. 한 축의 변경으로 owner+operation namespace를 분리하거나 원 decision을 다시 결속하지 않는다.
위 후보를 채택/반영하지 않아도 아래 물리 구조의 원자성/정합성 설계를 검토할 수 있다. 실제 해당 profile의 업무 admission/codec 활성화는 후보 해소와 수용 뒤다.

## 손실 없는 자료와 물리 상한

원장에는 [기존 필드 명세](descriptor-and-decision.md)·[witness 분류](witness-and-diagnostics.md)의 필수 의미를 보존한다.
암호화된 bytea 후보는 JSON 숫자/중복/presence 손실을 피하기 위한 저장 경계이며 codec 검증을 대체하지 않는다. DB가 암호문 안의 enum/pin을 검사하지는 못한다.
SQL의 임의 varchar 길이·jsonb 정규화·bytea truncate로 아직 미정인 wire 상한/동등성을 강제하지 않는다.
저장 byte 길이 CHECK의 정확 값은 선택된 profile의 최대 plaintext·envelope overhead·legacy inventory를 검증한 뒤 DDL에 반영한다.
이번에 권고1MiB를 모든 저장 row/witness/object의 상한으로 복사하지 않는다. 필수 witness 동수명과 bounded page/Decode는 별도 설계다.

## 구현/적용 순서

1. Context 후보의 의미·수치·profile/consumer/legacy와 canonical hash 일치를 리뷰해 채택 범위를 기록한다. 현재는 미채택이다.
2. 필요한 versioned YAML/registry/예제·resolved-schema/semantic vectors를 정리한다. shared schema를 일괄 축소하지 않는다.
3. [물리 모델](physical-model.md)·[SQL/잠금](sql-and-lock-plan.md)의 실제 제약/모든 writer·history/권한/복원 경계를 검증한다.
4. 명시 구현 범위와 DB 격리/단일 writer 인계를 확정한 뒤 codec/Store·업무 HTTP/Worker와 의미 수용을 수행한다.

문서 merge/기존 CI는 제품 후보 채택·물리 SQL 성공·업무 구현 전환/운영 활성화가 아니다.
