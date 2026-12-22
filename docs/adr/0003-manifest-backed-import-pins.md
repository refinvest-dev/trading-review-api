# ADR-0003 — Manifest 기반 Import pin 공급과 legacy 읽기 경계

상태: **Go 구현 방향 채택(2026-11-19)**. 사용자와 논의한 권고안을 재검토 후 반영하라는 요청에 따른다.
[Context ADR-084 보완](https://github.com/refinvest-dev/context/blob/42f1b51f8fb75e84063f8c5ef110052f6655861a/docs/TRADING_REVIEW_IMPORT_CREATE_POLICY.md)은 제품 정본이며 이 ADR은 공급/조립의 기술 방법을 정한다.
실제 provider·manifest 파일·runtime 설정·DB 호환성/운영 수용을 구현/검증했다는 뜻은 아니다.

신규 승인 profile의 hash/초기 단계·terms snapshot·원 출처/실패는 [Context ADR-085 적용](../design/import-pin-policy-adoption.md)으로 확정됐다. 이 기술 ADR의 manifest 공급과 함께 따르며 실제 구현/수용은 별도다.

## 문제

Create의 [현재 조립](../../internal/modules/tradingrecord/importing/create.go)은 필수 ResolvePins callback을 받지만 실제 승인 구현은 없다.
Core의 설정 JSON 구조 검사를 그대로 복사하면 등록/identity/Compute 지원을 증명하지 못한다.
신규 승인 조건을 원 receipt replay에 다시 요구하면 지원 종료·provider 장애 시 이미 접수한 Session을 복구하지 못한다.

## 결정

1. 초기 provider는 배포에서 검증한 불변 승인 manifest를 읽는다. 별도 registry 서비스/DB table·원격 동적 조회를 먼저 만들지 않는다.
2. manifest는 배포에 포함하거나 읽기 전용으로 공급한다. `.env`/process config는 경로와 profile 선택 정보만 공급하고 파일 내용을 요청마다 읽거나 변경하지 않는다.
3. provider 조립 시 완결된 한 snapshot을 검증해 불변 값으로 보관한다. profile 교체는 검증한 배포/재구성으로 수행하며 초기 hot reload는 도입하지 않는다.
4. current는 승인된 불변 profile을 선택하는 설정이다. policy·exact VersionSet·지원 근거를 서로 다른 current 읽기로 합성하지 않는다.
   생략 policy의 default와 명시 policy의 선택 규칙은 manifest에 명시하며 모호한 다중 후보·mutable fallback을 거절한다.
5. 구조·정본 identity·producer/consumer 지원 조합을 각각 검증한다. 파일 checksum·hash 문자열 형태·source commit만으로 승인하지 않는다.
6. Create마다 Compute 실시간 조회는 요구하지 않는다. 배포 snapshot의 지원 근거와 실제 실행 admission의 exact 지원 확인·운영 차단 gate를 구분한다.
7. legacy receipt decode는 신규 선택 목록과 분리한다. 입증된 과거 형식만 명시 decoder로 해석하고 원 raw JSON/ID/hash/mapping을 재작성하지 않는다.
8. 형식 미지원과 검증된 손상을 구분한다. 원 codec/projection이 확인되지 않은 값을 일반 JSON 재직렬화로 재해석하거나 current/default로 메우지 않는다.

manifest envelope의 schema 식별자와 파일 checksum은 공급 파일용 metadata다. public request/저장 VersionSet/fingerprint에 새 필드를 넣지 않는다.
실제 manifest schema·UTF-8/중복 key·크기/개수 제한·선택/오류 예제는 provider 구현 전에 [상세 설계의 gate](../design/import-pin-provider.md#구현-전-고정할-항목)로 고정한다.
초기 파일 schema/예산/선택의 기술 값은 후속 [파일 계약 V1](../design/import-pin-manifest.md)에 고정했다. 실제 loader·환경변수/readiness·production 승인은 활성화하지 않는다.

## 조립과 실패

업무 해석은 `tradingrecord/importing`의 outbound importpins adapter에 둔다. 기존 codec과 실제 소비하는 작은 Port를 재사용하며 빈 package/거대 registry abstraction을 추가하지 않는다.
config/파일 읽기 기술은 업무 승인 의미를 소유하지 않는다. bootstrap은 module root 공개 조립 API만 사용한다.
Domain/Application에서 env·파일·registry를 읽지 않고 기존 ResolvePins 능력으로 연결한다. 외부 준비는 business Tx 밖이다.

provider 구성 오류·파일 누락·hash/projection 불명확·모호한 선택이면 유효한 provider 조립을 실패시킨다. 가짜 V1/empty profile로 대체하지 않는다.
이것이 현재 미연결 route를 활성화하거나 모든 API/Worker 시작에 manifest를 강제한다는 뜻은 아니다. 실제 feature 조립/시작·readiness 연결은 후속 runtime 범위다.
구성 장애와 지원하지 않는 신규 policy, 저장 형식 미지원/손상을 구분하되 새 public 오류 code/status를 여기서 만들지 않는다.

정적 snapshot은 긴급 차단의 실시간 전파 장치가 아니다. 해당 실행/operation의 명시 gate가 요구되면 검증 가능한 경로로 적용해야 하며
구현되지 않은 gate를 통과했다고 간주하지 않는다. current 변경만으로 이미 준비한 pin을 바꾸거나 원 receipt를 새 실행으로 바꾸지 않는다.

## 대안과 적용 조건

| 대안 | 현재 판단 |
|---|---|
| 임의 `.env` VersionSet JSON | 구조 검사만으로는 승인 근거 부족. 초기 공급은 검증 가능한 파일/선택 정보로 제한 |
| 매 Create의 Compute 조회 | 지연/가용성 결합·원 replay 오용 위험. 현재 필수 아님 |
| 동적 DB registry | 온라인 변경·audit/전환 요구가 확인되면 별도 검토. 지금 생성하지 않음 |
| 배포 불변 manifest | 변경에 배포가 필요하지만 조합 리뷰/재현과 원 snapshot 보존이 명확하여 채택 |

기존 Core 설정 값은 legacy/대응 조사 자료다. 승인된 manifest나 실제 배포 digest 검증 증거로 자동 승격하지 않는다.
실제 코드 차이·계획·미실행은 [상세 설계](../design/import-pin-provider.md)와 [재검토 기록](../../engineering/IMPORT_PIN_PROVIDER_REVIEW.md)에 둔다.
