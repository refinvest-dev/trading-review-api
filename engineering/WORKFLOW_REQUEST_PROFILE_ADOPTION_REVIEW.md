# ADR-082 정책 채택 연결 검토

기준일:2026-11-16. 범위는 제품 정책의 재검토/채택과 Go 설계 연결이다. 업무 구현·실제 SQL 실행·운영 활성화 범위가 아니다.

## 정본과 검토 결과

Context 고정 commit `a3b474524c5b17152f8463005dc08147bc374b11`의 [ADR-082](https://github.com/refinvest-dev/context/blob/a3b474524c5b17152f8463005dc08147bc374b11/docs/DECISIONS.md#adr-082--reprocessing-request-validation-profile)·[정본](https://github.com/refinvest-dev/context/blob/a3b474524c5b17152f8463005dc08147bc374b11/docs/TRADING_REVIEW_REPROCESSING_REQUEST_PROFILE.md)을 따른다.
사용자의 권고안 재검토 후 진행 승인에 따라 원칙/시각·상한·encoding/오류 구분을 채택했다. ADR-080/081과 기존 key/receipt·hash/vector를 유지한다.
기존 Config hash/DTO 차이와 terms/body·200자/UTF8 bytes 조합 관측을 재대조했다. 과거 수치 보류/int32 후보를 최신 정책과 혼동하지 않도록 이력으로 표시했다.
정확 wire/profile·safe code/trace/cache/복합 오류 우선순위는 API 구현 전에 확정하고 caller/consumer·전체 hash 왕복·bounded decoder/HTTP 수용을 실제 적용 전에 확인한다.

## 변경과 검사 범위

[Go 적용 지도](../docs/design/workflow-request-profile.md)·제품/물리 경계를 갱신하고 준비도/agent/업무 지도·관련 receipt 판정표를 연결했다.
과거 리뷰/고정 SHA/source·기술 SQL 계획·기존 구현 사실은 보존한다. 문서 링크/anchor/고정 source path·fence·공백·허용 변경 범위와 사용자/환경 파일 보존 검사가 통과했다.
Go 변경20문서의 상대 링크462개·anchor6개·고정 source54개, 전체232문서의 상대 링크1460개를 검사했다.
Context 변경8문서의 상대 링크131개·anchor2개·고정 source13개를 검사했고 사용자/환경20파일 hash를 보존했다.
기존 Context Markdown 회귀3개·impact planner 회귀2개·Analytics 정적 검사·재처리 정적 검사(8operations/154examples/275cases/29rejected mutations)가 통과했다.
이는 기존 schema/도구 회귀이며 신규 profile runtime 수용이 아니다. read-only snapshot 영향 계획은 별도 local 기록으로 남기고 consumer snapshot을 직접 적용하지 않는다.

## 미실행·남은 조건

새 OpenAPI/HTTP handler·Store/codec·migration/SQL/DDL·Worker/업무 구현은 없다. 새 canonical vectors·실제 caller inventory·HTTP/DTO/Compute 전체 왕복·메모리/부하·업무/운영 E2E는 미실행이다.
SQL 계획은 여전히 미구현/미실행이며 실제 Run/control FK·writer 잠금·UNKNOWN/복원·단일 writer/DB history·키/ID 운영 인계 증거는 별도다.
ADR-073/074~079의 남은 범위·child/private/삭제 control 등 다른 제품 후보를 이번 채택으로 해소하지 않는다.
현재 상태는 [준비도](DESIGN_READINESS.md)와 [구현 현황](IMPLEMENTATION_STATUS.md)을 구분해 읽는다. 정책/수치를 다시 승인받거나 현재 API에 먼저 활성화하지 않는다.
