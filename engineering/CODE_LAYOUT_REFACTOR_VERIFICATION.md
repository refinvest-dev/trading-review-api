# Go 코드 전반 가독성 정리 검증

검증일: 2026-11-17. 기준 main: `9be1fe2674ba3a8f6ed45a9e219e23c1a14f50cd`.
신규 업무 구현에 앞서 기존 실행 코드·테스트·실험 코드의 읽기 흐름을 정리했다.
[줄바꿈 규칙](../docs/architecture/21-coding-conventions.md#줄바꿈과-의미-단위)을 실제 코드에 적용한 기록이다.

## 정리한 범위

추적 중인 Go 파일 129개를 확인했고 112개를 변경했다. generated Go 파일은 없다.
전체 행 수는 14872행에서 18802행으로 바뀌었다. 행 수 증가는 결과 기록이며 목표나 lint 기준이 아니다.

- 함수·타입 선언 사이와 실행 목적이 달라지는 지점에 빈 줄을 두었다.
- 호출과 바로 뒤 오류 검사, 자원 획득과 defer는 가까이 유지했다.
- 긴 조건식·인자 목록·signature·복합 literal과 압축된 callback 본문을 펼쳤다.
- 길게 묶인 일부 struct 필드를 같은 이름·순서·타입의 개별 선언으로 펼쳤다.
- 짧은 getter·단순 호출은 유지했다. 별도 helper·패키지·추상화는 추가하지 않았다.

검토 표본은 Account/Book Application, PostgreSQL Reader/Store, Domain 복원/검증,
Tx Runner, runtime 종료/HTTP 처리와 DB 경합·authority 실험 테스트다.
SQL/raw string·오류 메시지·payload와 시간/ID/hash literal의 원문은 보존했다.

## 동작 보존 검사

원본 129개 파일을 별도 로컬 보관하고 변경 전후 AST를 비교했다. 위치 정보는 제외하고,
묶인 struct 필드 선언만 같은 필드들의 개별 선언으로 정규화했다. 이 정규화 뒤 AST가 모두 일치했다.
주석 텍스트와 AST의 주석 연결도 비교에 포함했고, 모든 literal의 종류·원문·순서도 별도로 비교했다.
모든 후보의 비교 성공을 확인한 뒤 파일에 적용했으며 최종 소스에도 같은 검사를 다시 수행했다.
이는 이번 배치 변경의 검증이며 새 저장소 lint/CI 도구를 추가한 것은 아니다.

## 실행 검증

| 검사 | 실제 결과 |
|---|---|
| gofmt | 전체 129개 파일 검사 통과 |
| 모듈 | `go mod tidy -diff` 통과, go.mod/go.sum 보존 |
| build/vet | `go build ./cmd/...`, `go vet ./...` 통과 |
| 전체 회귀 | `go test -json -p 1 -count=1 -timeout=3m ./...`: 679개 test/subtest pass, 23개 package pass, 실패·skip 없음 |
| DB | loopback `refinvest_integration` 전용 fixture에서 실제 PostgreSQL 테스트 실행 |
| 변경 범위 | 비대상 저장소 상태, 사용자/환경 파일 20개 hash, 문서 링크·anchor·공백 검사 |

로컬 환경은 CGO를 사용하지 않아 race를 실행하지 않았다. PR의 정확 head CI는 별도로 확인한다.
업무 HTTP·Core relay·Compute 작업·신규 수용 E2E와 운영 DB 인계는 이번 작업 범위가 아니다.
기존 기술·업무 테스트 통과를 이 미구현 범위의 수용 성공으로 해석하지 않는다.
