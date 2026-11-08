# Snowflake 이전 추가 논의 재검토·반영 기록

상태: **설계/규약 리뷰**. 앞선 오류·version·시간/NULL·테스트/예제 논의를 context 정본과 실제 Go/Core
source에 대조했다. 사용자의 기존 Snowflake 결정은 변경하지 않는다. 제품 계약·runtime·DDL은 변경하지 않는다.

## 우려와 보완

| 항목 | 그대로 적용할 때의 우려 | 반영한 기준 |
|---|---|---|
| 오류 발생 경로 | 동일 Domain 오류를 New/Restore 모두 사용자 400으로 매핑 | 요청 값/저장 이상/generator 실패를 발생 경로로 구분 |
| wrapper/Join | raw driver 원문 유출·다중 원인 중 첫 분기만 보고 retry | 공개 오류 제한·안전한 진단·UNKNOWN/cleanup/cancel 우선 |
| version=0/+1 | 모든 모델/기존 데이터에 강제·Domain 변이마다 임의 증가 | mutable 신규 기본값/저장 원자 단위, 기존 상태/불변 결과 보존 |
| no-op | 소유권/삭제 Guard 확인 전 동일 값 성공 반환 | 현재 Guard 검증 후 no-op·version/이벤트 불필요 증가 생략 |
| Update 0건 | 무조건 VersionConflict 또는 NotFound로 오판 | 확인 가능한 원인만 분류, owner 정보 숨김·추가 조회도 같은 규약 |
| client stale 편집 | 서버 최신 load의 CAS만으로 오래된 화면 수정까지 차단한다고 오해 | client expectedVersion wire는 별도 context gate |
| 시간 | 모두 microsecond truncate·과거 Tx 시각으로 lease 판정 | metadata/원본 분리·필드별 precision·판정 시점의 DB clock |
| NULL/JSON | *T가 세 상태를 모두 표현·omitempty가 필수 zero 생략 | 계층별 표현·필요 시 Present/Null/Value·schema 기준 mapper |
| 테스트/예제 | mock/폴더 검사/로컬 snippet을 실제 DB·자동 CI 완료로 기록 | 목적별 실제 검사·상태/증적 구분·현 구현 진입점 |
| 멱등성 | scope를 새 namespace로 넣어 같은 key를 새 접수 | 기존 owner+operationId 유지, target은 semantic fingerprint |
| 목록/API | cursor·version·새 오류를 기존 공개 wire에 자동 추가 | 현재 page/size/total·ErrorResponse 유지, 변경은 정본 먼저 |

## 반영 위치

- [24 오류 규약](../docs/architecture/24-error-contracts.md): 계층/발생 경로·메시지·원인·관측·panic/취소.
- [23 저장 규약](../docs/architecture/23-reader-store-contracts.md): version/CAS·no-op·오류/재시도·client version.
- [25 값/시간](../docs/architecture/25-time-values-null.md): UTC/DB clock·precision·decimal/ID·NULL/세 상태.
- [26 테스트/문서](../docs/architecture/26-test-reference-docs.md): 계층별 테스트·표준 예제·4가지 문서 상태.
- [현재 구현 진입점](IMPLEMENTATION_STATUS.md): 현재 source·검증 범위·잔여 gate, 과거 보고서는 보존.
- AGENTS/ARCHITECTURE/04·07·08·11·21·recipes와 migration plan의 연결을 맞춘다.

## 검토 근거와 범위

context ADR-072/073/074, Trading Review API·Persistence·Core OpenAPI의 ErrorResponse/DecimalString/
PageMetadata, Core V1 Account/Book version=0·JPA adapter·TradingReview HTTP failure mapping, 현재
Runner/ownerquery/application/reader/logging/httpserver와 Go 공식 errors/time/json, PostgreSQL 17의
시간·retry 의미를 확인했다. 기존 query가 일부 실패를 ErrUnavailable로 축약하는 사실과 최종 규약을 구분한다.

Go 내부 기본 규약은 위 보완으로 적용한다. 새 공개 code/status/version·nullable/부분 수정 API·운영 수치·
실제 migration/ID 인계는 해당 정본/환경 gate를 유지한다. 우려를 덮기 위해 runtime 정책을 새로 활성화하지 않는다.

## Validation

- 문서 58개·상대 링크 341개·fence/공백·git diff --check·변경 scope 검사 통과.
- 24번의 완전한 error package block을 임시 독립 module에 추출해 Go 1.27.3/CGO_ENABLED=0의
  gofmt·go build ./...·go vet ./... 통과. unit/실제 DB/HTTP 의미를 검증한 것으로 기록하지 않는다.
- 기존 Domain Go block과 product/experiment/CI·dependency·DDL 불변, 사용자 .gitignore/.env.example byte 보존 확인.
- 로컬 전체 DB/race·E2E는 문서 작업에서 재실행하지 않았다. 기존 PR CI는 별도 확인한다.
- 생산 API·DB schema·원본/hash 입력·context 정본과 기존 Snowflake 정책은 변경하지 않았다.
