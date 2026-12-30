// Narrow adapter to transcribe.cpp's public C API. The stock CLI's JSON
// contains segments, while Transcribr needs the individual word boundaries.
#include <transcribe.h>
#include <cstdio>
#include <cstdlib>
#include <iostream>
#include <memory>
#include <string>
#include <vector>

static void check(transcribe_status status) {
    if (status != TRANSCRIBE_OK) {
        std::cerr << "transcribe.cpp: " << transcribe_status_string(status) << '\n';
        std::exit(1);
    }
}

int main(int argc, char **argv) {
    if (argc != 2) return 2;
    std::vector<float> pcm;
    float block[16384];
    while (size_t n = std::fread(block, sizeof(float), 16384, stdin)) {
        pcm.insert(pcm.end(), block, block + n);
    }
    if (std::ferror(stdin) || pcm.empty()) return 1;

    struct transcribe_session *session = nullptr;
    check(transcribe_open(argv[1], nullptr, nullptr, &session));
    std::unique_ptr<struct transcribe_session, decltype(&transcribe_session_free)>
        owner(session, transcribe_session_free);
    struct transcribe_run_params params;
    transcribe_run_params_init(&params);
    params.language = "en";
    params.timestamps = TRANSCRIBE_TIMESTAMPS_WORD;
    check(transcribe_run(session, pcm.data(), static_cast<int>(pcm.size()), &params));

    int count = transcribe_n_words(session);
    if (count == 0 && *transcribe_full_text(session)) {
        std::cerr << "Cohere returned text without word timestamps\n";
        return 1;
    }
    for (int i = 0; i < count; ++i) {
        struct transcribe_word word;
        transcribe_word_init(&word);
        check(transcribe_get_word(session, i, &word));
        if (!word.text) return 1;
        std::string text(word.text);
        for (char &c : text) {
            if (c == '\n' || c == '\r' || c == '\t') c = ' ';
        }
        std::cout << word.t0_ms << '\t' << word.t1_ms << '\t' << text << '\n';
    }
    return std::cout.flush() ? 0 : 1;
}
