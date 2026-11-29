# Book 목록 실제 서비스 수용 기록

ADR-088의 Book 목록은 Go의 독립 Main 선택과 Core Boot 중계에서 실행한다. 기본 비활성 설정은 유지한다.
Context의 [BL-A01~07 수용 기준](https://github.com/refinvest-dev/context/blob/02752398ec14de3b57daacf973c03dd392335d90/docs/TRADING_REVIEW_BOOK_LIST_POLICY.md#적용-순서와-미실행-수용-계획)과 아래 실행 범위를 연결한다.

- [경합·취소·종료 10개](https://github.com/refinvest-dev/integration/blob/bb10baaf50e20478e9e7a81f5f3452a9f8ea4bb7/evidence/book-list-service/2026-11-30-main.json)는 Book 단독 일반 Core·Go Main과 PostgreSQL에서 실행했다.
- [위임·페이지·소비자 7개](https://github.com/refinvest-dev/integration/blob/10bcead4f99159a057e83d4501e6d6468787e756/evidence/book-list-service/2026-11-30-wire.json)는 metadata·Account 목록·Book 목록을 함께 선택한 일반 Main에서 실행했다.
- [Go HTTP 구성요소](https://github.com/refinvest-dev/trading-review-api/blob/750b302950888fdf74a7f278ab1bc114d150960d/engineering/BOOK_LIST_HTTP_VERIFICATION.md)와 [Core 중계 구성요소](https://github.com/refinvest-dev/core-api/blob/72bbc787e4f766cfc6eba2a76f69f1c456e2cfda/engineering/BOOK_LIST_PROXY_VERIFICATION.md)의 범위는 해당 테스트를 따른다.

| 기준 | 실행해서 확인한 범위 | 남은 조건 |
|---|---|---|
| BL-A01 | 실제 Kotlin 세 프로필→Go 검증→Core의 primary authority. 잘못된 scope 조합 6개는 authority 전에 거절하고 Book operation 허용·회수 후 다른 읽기는 유지 | 실제 키 배포·긴급 회수와 운영 Member 등록 |
| BL-A02 | 기본/최대 paging, offset 214748364700, 중복 key·선행 0 오류, 없는/foreign parent 404, 삭제 parent 410, 소유한 빈 parent 200 | raw percent·HEAD/body·허용 최대 wire 표는 구성요소/정적 검사에 의존 |
| BL-A03 | 실제 PG의 ARCHIVED parent/Book, foreign parent, child/parent 삭제 상태와 tombstone이 공개 목록에 반영됨 | Raw-only 삭제, 실제 purge 뒤 proof와 전체 상태 조합 |
| BL-A04 | 삽입·Book 삭제·Account 삭제 commit 전 시작한 SELECT와 다음 요청, items/total·정렬을 관측 | SQL fixture 외 실제 삭제 Use Case와 모든 writer 경합 |
| BL-A05 | 실제 PG 101개 중 최대 100개·9필드·정렬·ID 문자열·`total: 101`. Core 중계가 합성 Long.MAX_VALUE 정수 토큰을 보존 | 16 KiB 항목·2 MiB payload 경계/decoder 변형은 구성요소 검사, 배포 heap·offset 성능은 별도 |
| BL-A06 | Book 단독과 세 조회 동시 선택. 실제 Go 요청의 DB 대기 취소, 브라우저 단절 뒤 연결/슬롯 반환, Core 정상/강제 종료 | 전체 배포 조합·lifecycle·실제 Go 프로세스 정상 종료와 운영 부하 |
| BL-A07 | Web 포함 계약 검사. tracked Web `src`의 Book 목록 consumer 조사와 실제 Core body에 대한 Node Fetch 수치 검사 | 실사용 소비자/브라우저 수용, 실제 운영 key/Member·DB/history/ID·backup restore·단일 writer |

실제 Core body의 합성 Long.MAX_VALUE는 `Response.json()`의 Number에서 반올림된다. Web `src` 조사에서는 Book 목록 호출 파일을 찾지 못했다. 새 consumer를 만들 때 integer 정밀도를 보존하는 파서나 명시적인 미지원 정책을 적용한다.

다음 개발 단위는 [CreateAccount 쓰기 계약](../docs/design/account-create-implementation.md)이다. 생성 scope, Member 권한과 commit 사이의 경합, 응답 유실 후 원 key 재시도 계약을 Context에서 좁게 확정한 뒤 Core→Go 생성 경로를 연결한다.
