# CreateBook 권한·레거시 재호출·커밋 복구 검증

[Context ADR-090](https://github.com/refinvest-dev/context/blob/d0a91535e630033ca3559d411625ca9f2836b2d2/docs/TRADING_REVIEW_CREATE_BOOK_POLICY.md)의
CB-P02~04를 [기존 CreateBook 저장 경로](BOOK_CREATION_VERIFICATION.md)에 연결했다. 검증은 일반 `NewBookCreator`(현재 `book.NewCreator`)와 격리 PostgreSQL을 사용한다. 새 HTTP·Main 조립은 후속이다.

## 권한과 잠금

`BookCreationOptions.AuthorizeOwner`(현재 `book.CreationOptions`)는 업무 트랜잭션 밖에서 한 번 호출하며 양수의 승인 revision을 반환한다.
Go는 재호출을 결정하는 트랜잭션과 신규 요청의 최종 트랜잭션 모두에서 **Member → 멱등 키 → 상위 Account → 기존 Book** 순서로 확인한다.
선행 조회에 Book이 없으면 업무 트랜잭션을 종료한 뒤 ID를 발급하고, 최종 트랜잭션에서 같은 권한 revision과 키를 재검사한다.

Go Store는 Auth 경계의 `lock_trading_book_create_member(bigint, bigint)`를 현재 트랜잭션에서 호출한다.
승인된 revision이면 잠금이 트랜잭션 종료까지 유지된다. 차단은 `ErrAuthorityDenied`, revision 변경·행 부재·함수 오류·잠금 예산 만료는 `ErrAuthorityUnavailable`로 전달한다.
현재 테스트의 [Auth SQL](../internal/testsupport/accountbook/testdata/book-creation-authority.sql)은 격리 schema fixture다.
테스트용 권위 응답이 넘긴 revision을 실제 PostgreSQL 잠금으로 검증하고 함수 실행 권한을 명시적으로 부여한 임시 role에는 Auth 업무 테이블 접근이 없는 것을 확인했다.
실제 Core Auth 함수 설치·권위 callback, 운영 role과 전체 writer 잠금 순서는 별도다.

## 재호출과 장애

- 상위 Account Guard를 확인한 뒤 기존 매핑의 fingerprint를 비교한다. 일치한 경우에만 같은 Tx에서 기존 Book을 잠그고 owner·상위 관계·venue·timezone·현재 상태와 저장 메타데이터를 확인한다.
- 레거시 timezone은 잠금이 걸린 메타데이터 조회에서 저장 원문을 반환한다. 신규 생성과 정상 Aggregate 복원은 계속 고정 catalog를 검사한다. 멱등 매핑·timezone·ID를 다시 쓰지 않는다.
- 커밋 결과가 불명확하면 `ErrOutcomeUnknown`과 빈 결과를 반환한다. 다음 요청에서 같은 키를 현재 권한과 기존 직렬화 경계로 다시 판정한다. 커밋 이전 키 조회가 miss여도 원 트랜잭션이 아직 끝나지 않았을 수 있다.

## 실제 PostgreSQL 검증

| 검증 | 실행한 범위 |
|---|---|
| Member 권한 | 선행 조회 뒤 차단 또는 차단 후 재허용, 차단이 재호출보다 먼저 commit, 생성·재호출의 Member 잠금이 commit까지 유지되는 경우, 권한 행·함수 부재와 잠금 timeout, 명시 role grant |
| 삭제·경합 | 상위 Account 삭제 선행 거절, Book 생성 선행 시 삭제 inventory 포함, 같은 키의 중복/충돌과 rollback의 기존 테스트 재실행 |
| 레거시 timezone | 동일 입력의 저장 원문 재호출, 새 키와 다른 입력 거절, 보관된 parent·삭제 Book·다른 owner·불일치 timezone·손상된 메타데이터 거절 |
| 커밋 응답 유실 | `COMMIT`은 성공했지만 응답 유실, `COMMIT` 미전송, `COMMIT` 진행 중 응답 연결 유실. `pg_blocking_pids`로 진행 중인 커밋의 경합을 확인하고 한 Book과 한 완료 매핑으로 수렴하는지 검증 |

기존 Account 및 Book 조회의 회귀, Go build·vet·패키지 경계도 검사했다. HTTP 상태·code·메시지와 내부 위임은 [내부 POST 검증](BOOK_CREATION_HTTP_VERIFICATION.md)에 기록한다.
운영 DB의 레거시 timezone 및 멱등 매핑 조사, 단일 쓰기 인계, 배포 활성화는 남아 있다.
