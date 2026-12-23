# Validate 접수의 normalization 도메인 검증

[ADR-099 접수 설계](../docs/design/import-validate-admission.md)의 구현 순서 1이다. 순수 계산만 구현했다.
Use Case·Store·SQL·route·Main 선택은 없으며 Run을 저장하거나 접수하지 않는다.

## 구현한 것

`internal/modules/tradingrecord/internal/domain/normalizationrun`(검증 당시 이름은 `normalization`)은 I/O 없이 다음을 계산한다.

| 구성 | 내용 |
|---|---|
| canonical JSON | RFC 8785의 V1 부분집합(문자열·int64·배열·객체). key는 UTF-16 code unit 순이고 JSON이 요구하는 문자만 이스케이프한다. 잘못된 UTF-8은 거절한다 |
| `Identity` | V1 입력 identity 9개 field. Session pin의 Analytics는 넣지 않고 상품·position mode·hash·timezone·artifact 구성을 검증한다. 입력이 달라지면 `inputSetHash`가 달라진다 |
| 키 | `LogicalKey`, `ComputeKey`, 공개 `ValidateFingerprint`. 결과 pair는 V1/V1만 허용한다 |
| `CanonicalText`·`CanonicalField` | 저장된 version 문서와 terms의 canonical 텍스트. 객체·배열·문자열·정수만 받고 중복 key·부동소수·U+FFFD를 거절한다. 제어 문자는 Core가 쓰는 대문자 `\u` 형식이다 |
| `NewAdmission` | Run·Attempt·Dispatch에 넣을 값 묶음. `input_json`의 `artifactId`는 숫자, `input_identity_json`의 ID는 문자열이다. Raw-only 삭제가 숫자로 영향 Run을 고르기 때문이다 |
| 정책 | `RetryPolicy`·`DeliveryPolicy` 검증과 `PT30M` 형식의 기간. 값은 호출자가 공급한다(배포 설정 key는 미정) |

## 고정 vector

기대값은 Go에서 다시 계산한 값이 아니라 **Core의 컴파일된 `NormalizationInputCanonicalizer`와
`NormalizationInputFingerprint`를 직접 실행한 출력**이다(core-api의 로컬 빌드, 소스 수정 없음).
[vectors_test.go](../internal/modules/tradingrecord/internal/domain/normalizationrun/vectors_test.go)가 일치를 확인한다.

| 확인 | 근거 |
|---|---|
| context fixture의 `inputSetHash` | context `wire-v1.json`과 같은 값 |
| 유니코드 identity | U+10000/U+E000 key 순서, `<>&`·U+2028·U+007F 비이스케이프, 개행·탭·따옴표·역슬래시 |
| 숫자 ID를 쓰는 typed identity | Go의 `Identity`가 Core의 같은 입력 hash와 일치 |
| `logical_key` | owner 7·generation 0, owner int64 최댓값·generation 3 |
| `compute_key` | generation 0과 3 |
| 공개 fingerprint | target 없음, 한글을 포함한 target(UTF-8 byte 길이 기준) |

이 vector로 설계 문서가 선행 조건으로 적은 "`logical_key`·`compute_key`·public fingerprint 고정 vector"가 채워졌다.

## 실행 결과

| 검사 | 결과 |
|---|---|
| `go test ./internal/modules/tradingrecord/internal/domain/normalization/` | 통과, 커버리지 92.0% |
| `go test ./internal/architecture` | 통과 |
| `go vet` | 통과 |

모두 PostgreSQL이 필요 없는 테스트다.

## 남은 일

- 접수 Use Case와 접수 전용 Store(잠금·claim·Insert·조건부 Update), PostgreSQL 통합 테스트
- 저장 pin·terms를 다시 읽는 경로와 catalog의 exact 지원 확인 method
- Validate용 Member 공유 잠금 함수(Auth 소유, 후보 이름만 가능)와 RetryPolicy·전달 정책의 배포 설정 key
- grant 갱신 기한 해석의 context 확인
- 내부 HTTP·위임·Main 선택(기본 off), Normalization Worker·결과 발행·Retry·Core 중계

이 기록은 순수 계산의 격리 검증이다. Validate 접수나 실제 서비스 수용을 뜻하지 않는다.
