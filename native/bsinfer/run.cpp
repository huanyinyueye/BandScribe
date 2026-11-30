#include <algorithm>
#include <cstdint>
#include <cstdio>
#include <cstring>
#include <new>

#include <dml_provider_factory.h>

#define BSINFER extern "C" __declspec(dllexport)

namespace {
const OrtApi *api = OrtGetApiBase()->GetApi(ORT_API_VERSION);
thread_local char error_message[2048];

int fail(const char *message) {
    std::snprintf(error_message, sizeof(error_message), "%s", message);
    return -1;
}

bool ok(OrtStatus *status) {
    if (!status) return true;
    fail(api->GetErrorMessage(status));
    api->ReleaseStatus(status);
    return false;
}

struct Model {
    OrtEnv *env = nullptr;
    OrtMemoryInfo *memory = nullptr;
    OrtSession *session = nullptr;

    ~Model() {
        api->ReleaseSession(session);
        api->ReleaseMemoryInfo(memory);
        api->ReleaseEnv(env);
    }
};

struct Result {
    OrtValue *values[2] = {};

    ~Result() {
        for (auto value : values) api->ReleaseValue(value);
    }
};
}

BSINFER int bsinfer_error(char *buffer, size_t capacity) {
    if (capacity == 0) return 0;
    const auto length = (std::min)(std::strlen(error_message), capacity - 1);
    std::memcpy(buffer, error_message, length);
    buffer[length] = '\0';
    return static_cast<int>(length);
}

BSINFER int bsinfer_open(const wchar_t *path, int directml, Model **output) {
    if (!api) return fail("unsupported ONNX Runtime C API version");
    auto model = new (std::nothrow) Model;
    if (!model) return fail("could not allocate ONNX model");
    OrtSessionOptions *options = nullptr;
    bool ready = ok(api->CreateEnv(ORT_LOGGING_LEVEL_ERROR, "BandScribe", &model->env)) &&
        ok(api->CreateCpuMemoryInfo(OrtArenaAllocator, OrtMemTypeDefault, &model->memory)) &&
        ok(api->CreateSessionOptions(&options)) &&
        ok(api->SetSessionLogSeverityLevel(options, 4));
    if (ready && directml) {
        const OrtDmlApi *dml = nullptr;
        ready = ok(api->DisableMemPattern(options)) &&
            ok(api->SetSessionExecutionMode(options, ORT_SEQUENTIAL)) &&
            ok(api->GetExecutionProviderApi("DML", ORT_API_VERSION, reinterpret_cast<const void **>(&dml))) &&
            ok(dml->SessionOptionsAppendExecutionProvider_DML(options, 0));
    }
    if (ready) ready = ok(api->CreateSession(model->env, path, options, &model->session));
    api->ReleaseSessionOptions(options);
    if (!ready) {
        delete model;
        return -1;
    }
    *output = model;
    return 0;
}

BSINFER void bsinfer_close(Model *model) {
    delete model;
}

BSINFER int bsinfer_run_options(OrtRunOptions **options) {
    return ok(api->CreateRunOptions(options)) ? 0 : -1;
}

BSINFER void bsinfer_terminate(OrtRunOptions *options) {
    api->ReleaseStatus(api->RunOptionsSetTerminate(options));
}

BSINFER void bsinfer_release_options(OrtRunOptions *options) {
    api->ReleaseRunOptions(options);
}

BSINFER int bsinfer_run(const Model *model, const OrtRunOptions *options,
                        const char *input_name, float *data, size_t length, const int64_t *shape,
                        size_t rank, const char *first, const char *second, Result **output) {
    auto result = new (std::nothrow) Result;
    if (!result) return fail("could not allocate ONNX outputs");
    OrtValue *tensor = nullptr;
    const char *names[] = {first, second};
    bool ready = ok(api->CreateTensorWithDataAsOrtValue(model->memory, data, length * sizeof(float),
        shape, rank, ONNX_TENSOR_ELEMENT_DATA_TYPE_FLOAT, &tensor));
    if (ready) {
        const OrtValue *inputs[] = {tensor};
        ready = ok(api->Run(model->session, options, &input_name, inputs, 1,
            names, second ? 2 : 1, result->values));
    }
    api->ReleaseValue(tensor);
    if (!ready) {
        delete result;
        return -1;
    }
    *output = result;
    return 0;
}

BSINFER int bsinfer_output(const Result *result, size_t index, float **data, size_t *length) {
    if (index >= 2 || !result->values[index]) return fail("invalid ONNX output index");
    const auto value = result->values[index];
    OrtTensorTypeAndShapeInfo *info = nullptr;
    ONNXTensorElementDataType type = ONNX_TENSOR_ELEMENT_DATA_TYPE_UNDEFINED;
    bool ready = ok(api->GetTensorTypeAndShape(value, &info)) &&
        ok(api->GetTensorElementType(info, &type)) &&
        ok(api->GetTensorShapeElementCount(info, length));
    api->ReleaseTensorTypeAndShapeInfo(info);
    if (!ready) return -1;
    if (type != ONNX_TENSOR_ELEMENT_DATA_TYPE_FLOAT) return fail("expected float32 ONNX output");
    void *memory = nullptr;
    if (!ok(api->GetTensorMutableData(value, &memory))) return -1;
    *data = static_cast<float *>(memory);
    return 0;
}

BSINFER void bsinfer_release_result(Result *result) {
    delete result;
}
