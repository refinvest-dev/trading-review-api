# Book 목록 정책·wire 적용 검토

기준일:2026-11-29. [ADR-088 정본](https://github.com/refinvest-dev/context/blob/b507b163c22e445bb3c0160b87e3f50db3d4408d/docs/TRADING_REVIEW_BOOK_LIST_POLICY.md)·[wire/consumer](https://github.com/refinvest-dev/context/blob/b507b163c22e445bb3c0160b87e3f50db3d4408d/docs/TRADING_REVIEW_BOOK_LIST_WIRE_CONTRACT.md)의 BL-P01~04를 연결했다.
기존 ListBooks Query/Reader·단건/Account 목록 구현은 변경하지 않았다. 현재 runtime과 새 계약 지원을 구분한다.

| 경계 | 확정/검토 | 후속 |
|---|---|---|
| profile |기존 audience·Book 전용 scope/operation·현재 authority·parent 소유권 분리 |Go typed profile/caller permission·Core issuer/state 구현 |
| input |operation 전용 canonical path·strict page/size·int64 offset |raw ingress parser/Core 재구성·400/parent404/410 실제 수용 |
| response |9필드·parent 일치·ID string/total int64·pointer 미제공·16 KiB/2 MiB |bounded serializer/strict decoder·큰 total/byte 경계 |
| decoder |depth3/token4096·array100·9필드100개2011 tokens 계산 |Go/Core의 실제 parser/할당/stream 검증 |
| 수명 |no-store/trace·body/decode deadline·cancel/drain·독립 선택·fallback 금지 |실제 Main/PG·HTTP/브라우저/운영 |

Context 정적 checker는 schema/examples·query/path·scope 교차·페이지/오류/byte·mutation을 검사한다. 이 reference는 Go runtime 의존성이 아니다.
기존 Account Main16개·snapshot8개 성공을 Book BL-A에 합산하지 않는다. 새 Book BL-A·실제 issuer/HTTP/SQL 경합·부하/운영 인계는 미실행이다.
변경 Markdown의 링크/고정 source·공백·허용 범위와 사용자/환경 파일을 별도로 검사한다. 실제 결과는 PR의 검증 기록과 로컬 감사 JSON을 따른다.
