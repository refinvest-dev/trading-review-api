# ImportSession 목록의 JSON 크기 검증

[Core #181](https://github.com/refinvest-dev/core-api/pull/181)에서 같은 저장 크기의 100개 Session이 HTML 이스케이프 때문에
98,074,335 bytes에서 298,074,335 bytes까지 늘어났다. [Go 목록 인코더](../internal/modules/tradingrecord/importing/internal/adapter/http/importsession/list_response.go)는
공유 DTO 변환을 사용하고 `application/json` 목록에 `SetEscapeHTML(false)`를 적용한다. 인용부호, 역슬래시, 제어문자의 JSON 규칙은 적용된다.
목록 전체의 Content-Length와 제한은 실제 인코딩한 본문을 기준으로 검사한다.

[회귀 테스트](../internal/modules/tradingrecord/importing/internal/adapter/http/importsession/list_test.go)는 기존 단건 DTO와 목록 DTO를
JSON으로 비교한다. HTML 문자와 인용부호, 줄바꿈, 한글, 보충 평면 문자, U+2028·U+2029, 중첩 JSON과 53비트 초과 정수,
페이지 total의 int64 및 정확한 byte 상한을 확인했다.

## 실제 PostgreSQL·TLS 측정

[격리 측정](../internal/modules/tradingrecord/tests/integration/importcreate/session_list_http_measurement_test.go)은
128 MiB 상한, 60초 요청 예산, 2개 슬롯을 사용했다. 표의 시간과 heap은 로컬 단일 실행에서 관측한 값이다.
동시 두 요청의 완료 시간은 늦게 끝난 요청까지 포함하며 피크 heap은 테스트 프로세스 기준 대비 샘플이다.
단일 요청의 측정은 후속 검증용 응답 파일 기록을 포함한다.

| 요청 | 본문 bytes/건 | JSON 토큰/건 | 완료 시간 | 기준 대비 피크 heap |
|---|---:|---:|---:|---:|
| 범위 밖 빈 페이지 | 44 | 11 | 약 20ms | 약 0.5 MiB |
| 일반 20개 | 31,883 | 1,891 | 약 58ms | 약 0.8 MiB |
| 기존 큰 페이지 100개 | 98,074,335 | 6,011,611 | 약 6.19초 | 약 205 MiB |
| 기존 큰 페이지 100개 2건 동시 | 98,074,335 | 6,011,611 | 약 9.90초 | 약 380 MiB |
| `&`가 많은 100개 | 98,074,335 | 6,011,611 | 약 6.37초 | 약 199 MiB |
| 짧은 issue가 많은 100개 | 95,630,035 | 12,131,611 | 약 7.52초 | 약 203 MiB |

모든 샘플은 200과 정확한 Content-Length를 반환했다. 기존 큰 페이지의 SHA-256은 변경 전 포착본과 일치했다.
HTML 사례는 Session마다 5,000개 issue에 각각 `&` 80개를 포함한 이전 실패 데이터다. 결과는 약 284 MiB에서 약 94 MiB로 줄었다.
토큰 밀집 사례는 Session마다 짧은 issue를 15,150개 넣었다. 토큰 집계는 JSON의 구조 토큰, 필드명, 문자열·숫자·리터럴을 센다.

## Core decoder 재검증

포착본을 [Core #181 시험 코드](https://github.com/refinvest-dev/core-api/blob/3380c64b37871bd099a3e6d6c3766543c2641135/tradingreview/adapter/reviewapi/src/test/kotlin/com/refinvest/core/tradingreview/adapter/reviewapi/ImportSessionListRelaySizingTest.kt)에서
TLS로 재생했다. `&` 사례는 메모리와 임시 파일 방식의 단일·동시 두 요청에서 DTO 검증을 통과했고 출력의 길이·SHA-256이 일치했다.
95,630,035 bytes의 토큰 밀집 사례는 같은 파서가 12,000,001번째 토큰에서 거절했다. 128 MiB 수신 상한을 통과한 후에 발생한
`StreamConstraintsException`을 확인했다. 현재 1,200만 토큰 시험값은 100개 전체 DTO를 수용하는 한도로 사용할 수 없다.

## 응답 상한 검토

- 기존 DB의 column 폭과 현재 projection을 전제로, Session당 저장 quality 1 MiB, pin 32 KiB와 나머지 DTO 값을 합산한다.
  설정한 목록 인코더에서는 이 두 raw JSON의 compaction이 입력 크기를 늘리지 않는다. quality의 capability 합성에는
  JSON object key와 구분자만 추가된다. 그 외 필드는 현재 Session·Artifact의 bounded column과 고정 응답 구조를 따른다.
  128 MiB는 이 구조와 실측에 근거한 다음 격리 시험의 byte 상한 후보로 유지한다.
- 최대 페이지의 수용 여부는 byte뿐 아니라 토큰 수와 Core의 처리 비용에도 달려 있다.
  Core 목록 decoder의 항목별·페이지 전체 토큰 상한은 허용되는 배열·맵의 크기와 depth를 기준으로 다시 검증한다.
  timeout 및 동시성 수치는 실제 Core→Go 응답, downstream write와 실패·취소 경로를 측정한 뒤 확정한다.
  Go Main과 Core relay 연결은 그 수용 단계에서 진행한다.

## 재현

`TRADING_REVIEW_MEASURE_IMPORT_LIST=1`과 격리 DB를 설정한 뒤 실행한다. 추가로
`TRADING_REVIEW_IMPORT_LIST_CAPTURE_DIR`에 존재하는 빈 로컬 디렉터리를 설정하면 단일 요청 본문을 저장한다.
기존 파일은 덮어쓰지 않는다.

```sh
go test -count=1 -timeout=4m -v -run '^TestImportSessionListHTTPMeasurement$' ./internal/modules/tradingrecord/tests/integration/importcreate
```
