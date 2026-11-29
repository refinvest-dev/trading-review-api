# Book 목록 정책·wire 적용 검토

기준일:2026-11-29. [ADR-088 정본](https://github.com/refinvest-dev/context/blob/b507b163c22e445bb3c0160b87e3f50db3d4408d/docs/TRADING_REVIEW_BOOK_LIST_POLICY.md)·[wire/consumer](https://github.com/refinvest-dev/context/blob/b507b163c22e445bb3c0160b87e3f50db3d4408d/docs/TRADING_REVIEW_BOOK_LIST_WIRE_CONTRACT.md)의 BL-P01~04를 연결했다.
기존 ListBooks Query/Reader·단건/Account 목록 구현은 변경하지 않았다. 현재 runtime과 새 계약 지원을 구분한다.

| 경계 | 확정/검토 | 후속 |
|---|---|---|
| profile |Book typed profile/caller permission·Go admission 구현 |실제 Core issuer/state/Book operation 지원 |
| input |Go raw path/query·기존 Query/Reader·parent404/410·HTTP 격리 검증 |Core 재구성과 public error 일치 |
| response |9필드·parent/ID/total·bounded serializer 구현 |Core strict decoder/stream·Web precision |
| decoder |depth3/token4096·array100·출력2011 tokens 구조 |Core 실제 parser/할당/stream 검증 |
| 수명 |Go context/authority·취소/close·실제 PG 검증 |Book Main/normal/forced drain·Core/브라우저/운영 |

Context 정적 checker는 schema/examples·query/path·scope 교차·페이지/오류/byte·mutation을 검사한다. 이 reference는 Go runtime 의존성이 아니다.
기존 Account Main16개·snapshot8개 성공을 Book BL-A에 합산하지 않는다. [Go capability의 실제 검증/실패·미실행](BOOK_LIST_HTTP_VERIFICATION.md)을 따른다. 전체 Book BL-A·실제 Core issuer/Main E2E·전체 SQL writer/부하/운영 인계는 미완료다.
변경 Markdown의 링크/고정 source·공백·허용 범위와 사용자/환경 파일을 별도로 검사한다. 실제 결과는 PR의 검증 기록과 로컬 감사 JSON을 따른다.
