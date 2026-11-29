# Book 목록 HTTP·권한 채택 적용

적용일:2026-11-29. [Context ADR-088/BL-P01~04 정본](https://github.com/refinvest-dev/context/blob/b507b163c22e445bb3c0160b87e3f50db3d4408d/docs/TRADING_REVIEW_BOOK_LIST_POLICY.md)은 채택됐다. [wire/consumer 상세](https://github.com/refinvest-dev/context/blob/b507b163c22e445bb3c0160b87e3f50db3d4408d/docs/TRADING_REVIEW_BOOK_LIST_WIRE_CONTRACT.md)는 정적으로 반영했다. **[Go module admission/HTTP](../../engineering/BOOK_LIST_HTTP_VERIFICATION.md)는 격리 구현했고 실제 Core authority/consumer·Main/E2E·운영 수용은 후속**이다.
[ADR-083 ListBooks 의미/기존 구현](book-list-implementation.md)와 [격리 SQL 검증](../../engineering/BOOK_METADATA_VERIFICATION.md)은 이미 존재한다.
기존 Query/Reader/Application·SQL은 유지하고 Book profile/permission·명시 module admission/HTTP Handler를 연결했다. Core authority registry·Main flag·migration은 추가하지 않는다.

## 기존 코드와 재사용 경계

| 현재 코드 | 후속 책임·주의점 |
|---|---|
| [ListBooksQuery/BookPage](../../internal/modules/tradingrecord/contract/ownerquery/list_books.go) | owner는 검증된 identity에서, AccountID는 path에서 구성. API DTO와 C/Q/Result는 분리. 내부 int64 page를 HTTP int32 상한으로 축소하지 않음 |
| [BookListReader](../../internal/modules/tradingrecord/internal/adapter/outbound/postgres/ownerquery/list_books.go) | parent/Guard/items/count 한 statement·ARCHIVED 허용·삭제 child 제외·안정 정렬을 보존. HTTP에서 별도 parent SELECT를 앞세우지 않음 |
| [기존 Book DTO](../../internal/modules/tradingrecord/internal/adapter/inbound/http/ownerquery/response.go) |9필드/16 KiB 선례. 내부 displayName·조회하지 않은 latest pointer를 노출하지 않음. 목록 전용 validation/encoded 예산 필요 |
| [Account 목록 wire](account-list-wire-contract.md)·[실제 서비스 수용](../../engineering/ACCOUNT_LIST_SERVICE_ACCEPTANCE.md) | query/body/취소·모듈 조립의 선례. Book 전용 scope/operation·parent404/410·9필드 decoder를 별도 검증 |

## 확정한 네 항목

1. 기존 audience+Book 목록 전용 exact scope/operation·authority state를 사용한다. 단건 read/Account 목록 허용·flag를 상속하지 않는다.
2. HTTP page/size·canonical parent path·strict query를 적용한다. parent404/410은 정상 빈 목록과 구별하며 ADR-083 의미는 재승인하지 않는다.
3. 9필드 item·optional pointer 미제공·ID string/total int64·16 KiB/2 MiB 상한을 operation 전용 schema로 고정한다.
4. 기존 오류 registry/no-store/trace·독립 선택·요청 deadline/body/drain 원칙을 적용한다. Account 목록의404/410 거절을 그대로 복사하지 않는다.

세부 의미/오류 registry·BL-A01~07은 Context 정본이 소유한다. 과거 DRAFT로 재승인하지 않는다. Go Book admission/HTTP의 명시 격리 구현 범위와 남은 Core/Main 수용을 구분한다. 이번 capability를 Main route에 자동 mount하지 않는다.

## 채택 후 구현 순서

1. Context operation 전용 query/item/page/error·internal GET·authority scope·consumer 계약은 정적으로 반영됐다. Core/Web snapshot 전파와 현재 consumer/runtime 미지원 범위를 확인한다.
2. Go owneradmission에 Book 목록 exact profile/caller operation을 넣고 모듈 root→internal composition에서 실제 소비할 Handler만 조립한다. 기능 파일은 기존 package 안에서 시작하며 새 레이어/DI 도구·모든 Use Case 공통 interface를 만들지 않는다.
3. 기존 ListBooks Application/Tx-bound capability에 검증 identity를 전달한다. authority는 DB Tx 밖, 조회는 Store 대신 Reader, ID/clock/receipt/job/ACK 생성 없음. parent 오류/rows 정리·request 취소를 보존한다.
4. Core의 별도 issuer/authority/strict decoder·proxy와 두 Main의 독립 선택/공유 수명에 연결한다. 선택 실패의 legacy fallback 금지. 새 Book scope는 실제 caller state에서 명시 허용한다.
5. integration 계약 sync 후 일반 Core/Go/authority/PG의 Book 목록 BL-A를 실행한다. 최대 page/부모×child archive/삭제·경합·취소/drain·운영 gate는 증거 단위로 구분한다.

물리 함수/파일·deadline/동시성·부하의 정확값은 확정된 계약과 decoder 제한 안에서 상세화한다. 확정한 의미를 임의 기본값으로 바꾸지 않는다. token4096/depth3·array100·9필드100개2011 tokens와 byte/문자 상한은 wire 상세를 따르며 실제 Go encoder/parser 수용으로 확인한다.
