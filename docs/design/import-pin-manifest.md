# Import pin manifest 파일 계약 V1

상태: [ADR-0003](../adr/0003-manifest-backed-import-pins.md)에 따른 초기 공급 파일의 기술 계약이다.
provider/loader·승인 profile은 아직 구현/활성화하지 않았다. 제품 의미는 [ADR-084](https://github.com/refinvest-dev/context/blob/ff7d0695c737c005d2f605699105bbbc8501273b/docs/TRADING_REVIEW_IMPORT_CREATE_POLICY.md)를 따른다.
manifest envelope 형식과 기존 Session pin/Compute wire/hash는 별개다.

신규 승인 hash·초기 Normalizer/Reconstruction·terms snapshot·원 출처/실패는 [ADR-085 적용](import-pin-policy-adoption.md)을 따른다. 아래 Schema/합성 예시는 공급 shape이며 실제 승인은 아니다.

## 파일과 값

[JSON Schema](import-pin-manifest-v1.schema.json)는 envelope의 shape를 정의한다. [예시](import-pin-manifest-example.json)는 **구조 검증 전용 synthetic 예시**다.
예시의 component/composite hash와 approvalEvidenceSha256은 실제 등록/지원 승인 증거가 아니다. 이 파일을 production 승인 profile로 배포하지 않는다.

| 필드 | 계약 |
|---|---|
| schemaVersion | 정수 1. 공급 envelope 해석용이며 public request·저장 pin/hash에 추가하지 않음 |
| manifestID | 1~100 ASCII `[A-Za-z0-9][A-Za-z0-9._-]*`. 다른 내용으로 같은 ID를 재사용하지 않으며 실제 byte digest도 배포 기록에서 확인 |
| defaultProfileID | policy 생략/null일 때 선택할 profileID. 정확히 존재하고 policyBindings의 해당 policy와 일치 |
| policyBindings | 명시 dataPolicyVersion → profileID. policy당 정확히 한 선택, 자동 정렬/가까운 버전 선택 없음 |
| profiles | profileID가 유일한 1~16개 profile. 모든 profile은 자기 policyBindings의 단일 대상이어야 함 |
| profile.policy | 기존 5개 policy 값. data/retention/masking/deletion ID는 현재 저장 column에 맞는 1~100 scalar·Domain의 불변 ID 검증, evidenceRetention=BOOK_LIFECYCLE |
| profile.versionSetJSON | 기존 nested VersionSet JSON을 담은 문자열. outer JSON을 decode한 문자열의 UTF-8 bytes를 그대로 codec/저장에 전달 |
| profile.approvalEvidenceSha256 | 검토한 외부 불변 승인 근거 artifact의 SHA-256 참조. self-declared approved flag가 아니며 값/파일 checksum만으로 승인하지 않음 |

defaultProfileID와 policyBindings는 같은 파일 안의 단일 선택 근거다. 별도 env 값으로 그중 일부만 override해 다른 조합을 만들지 않는다.
V1은 독립적인 env default/profile override나 hot reload를 도입하지 않으며 실제 env 이름/시작 연결도 아직 없다.

프로필/manifest ID는 공급 artifact 식별자다. policyBindings의 key는 기존 dataPolicyVersion이며 public API가 profileID를 받도록 바꾸지 않는다.
명시 policy의 binding이 없으면 신규 정책 미지원, binding이 다른 policy를 가리키거나 중복 profileID/dangling ref면 구성 오류다.
미참조 profile을 파일에 남겨 사실상 다른 catalog를 합성하지 않는다. 보존용 legacy decoder catalog는 신규 선택 목록과 분리한다.

versionSetJSON의 string 표현을 택한 이유는 이미 구현된 ImportPinProfile/codec의 원문 보존 계약이다.
outer escape가 달라도 decode된 string bytes가 같으면 같은 pin이다. 원 pin을 parse 후 Marshal하여 다시 저장하지 않는다.
unknown envelope/policy/profile field·중복 JSON key·잘못된 UTF-8/단독 surrogate·trailing token·BOM을 거절한다. schemaVersion은 정수 literal 1이며 float/exponent 표기를 허용하지 않는다.
JSON Schema는 중복 key/byte/Unicode 원문 문제와 cross-reference/승인 의미를 단독 검증하지 못한다.

## 초기 자원 제한

아래는 작은 배포 metadata의 startup 비용을 제한하는 기술 값이다. public request 예산/운영 처리량이나 기존 DB 읽기 허용 범위를 바꾸지 않는다.
ADR-082의 요청 한도를 복제하지 않으며 실제 profile을 조사한 뒤 부족하면 공급 파일 계약을 명시적으로 재검토한다.

| 대상 | 제한/측정 |
|---|---|
| 파일 | 최대 262144 bytes(256 KiB), strict UTF-8. 제한+1 byte까지 읽어 초과 감지 후 전체 parse 금지 |
| profiles / policyBindings | 각각 1~16. 전체 목록을 모두 검사한 뒤 선택 |
| outer container depth | object/array마다 +1, root=1, 최대 4. string 속 JSON은 별도 검사 |
| decoded versionSetJSON | profile당 최대 32768 UTF-8 bytes(32 KiB), outer escape bytes와 구분 |
| inner container depth | root object=1, 최대 3. 현재 정상 metadata shape는 codec도 검증 |
| terms map | 최대 128 entries, instrument key 1~200 scalar. 명시 empty map 허용은 실제 instrument 지원 승인이 아님 |
| 해당 Analytics metric map | 기존 codec의 정확한 3 metric ID. version 값은 기존 Domain 제한 적용 |

파일 전체/각 string/map 제한을 모두 만족해야 한다. 예를 들어 16개 profile이 각각 32 KiB까지 꽉 차면 전체 파일 한도를 넘으므로 거절한다.
scalar와 UTF-8 bytes를 혼용하지 않는다. outer Schema의 maxLength는 scalar upper bound이며 실제 32 KiB 검사는 별도다.
제한값은 loader의 실측 메모리 상한을 입증한 결과가 아니다. decoder가 중복/key/map 전체를 받은 뒤에야 검사하는 구현은 원문 byte 제한을 먼저 적용해야 한다.

## 선택·승인·실패

파일 읽기/전 profile의 구조 검증 → 중복/참조/정책/예산 확인 → 정본 identity 검증 → 신뢰된 승인 근거/배포 지원 확인 → 불변 snapshot 조립 순서다.
파일/approval 근거의 digest 참조를 실제 신뢰한 공급물과 대조한다. manifest의 자기 선언만으로 외부 근거를 발견/승인했다고 표시하지 않는다.
승인 근거/terms/release의 Schema·예산·참조는 [payload V1](import-pin-supply-contract.md), 외부 신뢰 입력과 검증 순서는 [release 계약](import-pin-release-verification.md)을 따른다. 정본 vector는 고정됐으며 실제 artifact/지원 근거·provider 수용은 [대응 검토](import-pin-compute-mapping.md)의 남은 gate다.
근거를 확인할 수 없으면 provider 조립은 실패하며 Schema 통과만으로 ResolvePins를 연결하지 않는다.

| 상황 | 내부 의미/처리 |
|---|---|
| 알 수 없는 schema·중복/unknown·참조 불일치·예산 초과 | 구성 오류. 유효한 provider 생성 없음 |
| 정상 provider에서 명시 policy binding 없음 | 신규 정책 미지원, 기존 ErrVersionUnavailable 경계. 새 public code 없음 |
| 필요한 승인 근거 부재·실제 hash 불일치·지원 조합 미입증 | 승인 실패, provider 생성 없음. 임의 V1/default 보정 없음 |
| current 설정만 변경됨 | 검증된 새 배포/재구성에서 교체. 진행 중 prepared pin·기존 Session 변경 없음 |
| known replay / legacy 형식 미지원 | 신규 manifest 조회 경로와 분리. 현재 Guard·원 receipt 또는 안전한 저장 오류 |

초기에는 env 변수명·feature 시작/readiness 연결·긴급 차단 구현을 활성화하지 않는다. 모든 API/Worker가 무조건 manifest를 요구하는 설정도 아니다.

## 검증 범위

envelope shape·참조/선택/자원 제한은 예시·변형 사례로 정적 검증한다. 이는 provider/Compute/DB 수용이 아니다.
ADR-085 계산 규칙과 [신규 고정 vector](../../engineering/IMPORT_PIN_VECTOR_REVIEW.md)는 확정/독립 검증됐다. [출처 관계](import-pin-physical-storage.md)는 기술 우선안이고 [artifact 공급 payload](import-pin-supply-contract.md)·[신뢰 검증 계약](import-pin-release-verification.md)은 고정/정적 검증했다. 실제 승인 근거·FK/SQL·legacy DB inventory/consumer 수용 전 production provider 활성화는 열린 gate다.
[검토 기록](../../engineering/IMPORT_PIN_MANIFEST_REVIEW.md)에서 실제 수행 범위를 확인한다.
