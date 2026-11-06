# 문서 소유권

`architecture/`는 Go 저장소 소유 구현 문서다. context 제품 정본의 복사본이 아니다.
현재 정본은 `../../../context`에서 직접 읽는다. 후속 snapshot은 `docs/context/`처럼 별도
namespace에 두고 동기화 manifest·revision을 함께 관리한다. 경로는 도구 parameter로 변경 가능해야 한다.
context의 `ARCHITECTURE.md`를 이 저장소의 루트 `ARCHITECTURE.md`에 덮어쓰지 않는다.

`GIT_WORKFLOW.md`는 이 저장소 소유의 Git 규칙이다. Core 규칙을 기준으로 채택했으며
context snapshot 동기화 대상에 포함하지 않는다.
